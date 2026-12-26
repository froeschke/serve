package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/proxy"
	"github.com/froeschke/serve/internal/state"
)

const (
	networkMigrationFile = "network-aliases-v2.done"

	managedLabel        = "dev.serve.managed"
	projectLabel        = "dev.serve.project"
	roleLabel           = "dev.serve.role"
	composeProjectLabel = "com.docker.compose.project"
	composeServiceLabel = "com.docker.compose.service"
	traefikEnableLabel  = "traefik.enable"
	traefikNetworkLabel = "traefik.docker.network"
)

func (a *App) syncProjectNetworks(ctx context.Context, c *Context) (bool, error) {
	return syncServiceNetworks(
		ctx,
		a.Docker,
		plan.ProxyNetwork,
		a.Paths.ProjectDir(c.Environment.ID),
		c.Environment.ComposeProject,
		a.composeFiles(c),
		c.Plan,
	)
}

func syncServiceNetworks(ctx context.Context, d *docker.CLI, proxyNetwork, projectDir, composeProject string, files []string, p *plan.RuntimePlan) (bool, error) {
	containers, err := d.ComposePS(ctx, projectDir, composeProject, files, true)
	if err != nil {
		return false, fmt.Errorf("inspect project containers: %w", err)
	}
	byService := map[string]docker.Container{}
	for _, container := range containers {
		if container.Service != "" && container.ID != "" {
			byService[container.Service] = container
		}
	}
	changedRunning := false
	var problems []error
	for _, svc := range p.Services {
		container, ok := byService[svc.ID]
		if !ok {
			continue
		}
		attachProxy := false
		for _, network := range svc.Networks {
			if network == plan.ProxyNetwork {
				attachProxy = true
				break
			}
		}
		changed, err := reconcileContainerNetworks(ctx, d, proxyNetwork, p.ProjectID, svc.ID, attachProxy, container.ID)
		if err != nil {
			problems = append(problems, fmt.Errorf("service %s: %w", svc.ID, err))
			continue
		}
		if changed && attachProxy && strings.EqualFold(container.State, "running") {
			changedRunning = true
		}
	}
	return changedRunning, errors.Join(problems...)
}

func reconcileContainerNetworks(ctx context.Context, d *docker.CLI, proxyNetwork, projectID, serviceID string, attachProxy bool, containerID string) (bool, error) {
	networks, err := d.ContainerNetworks(ctx, containerID)
	if err != nil {
		return false, fmt.Errorf("inspect container networks: %w", err)
	}
	endpoint, attached := networks[proxyNetwork]
	if !attachProxy {
		if !attached {
			return false, nil
		}
		if err := d.NetworkDisconnect(ctx, proxyNetwork, containerID); err != nil {
			return false, fmt.Errorf("disconnect %s from %s: %w", containerID, proxyNetwork, err)
		}
		return true, nil
	}
	wantAlias := plan.ProxyAlias(projectID, serviceID)
	if attached && aliasesMatch(endpoint.Aliases, wantAlias) {
		return false, nil
	}
	if attached {
		if err := d.NetworkDisconnect(ctx, proxyNetwork, containerID); err != nil {
			return false, fmt.Errorf("disconnect %s from %s: %w", containerID, proxyNetwork, err)
		}
	}
	if err := d.NetworkConnect(ctx, proxyNetwork, containerID, wantAlias); err != nil {
		return false, fmt.Errorf("connect %s to %s as %s: %w", containerID, proxyNetwork, wantAlias, err)
	}
	return true, nil
}

func aliasesMatch(aliases []string, want string) bool {
	return len(aliases) == 1 && aliases[0] == want
}

func (a *App) refreshProxyAfterNetworkChange(ctx context.Context, changed bool) error {
	if !changed {
		return nil
	}
	if err := proxy.New(a.Paths, a.Global, a.Docker).Restart(ctx); err != nil {
		return fmt.Errorf("refresh the shared proxy after network changes: %w", err)
	}
	return nil
}

func (a *App) ensureNetworkMigration(ctx context.Context) {
	marker := filepath.Join(a.Paths.StateDir, networkMigrationFile)
	if _, err := os.Stat(marker); err == nil {
		return
	}
	changed, err := a.reconcileRunningManagedContainers(ctx)
	if err != nil {
		a.UI.Warn("could not reconcile existing container network attachments: %v", err)
		return
	}
	if err := a.refreshProxyAfterNetworkChange(ctx, changed); err != nil {
		a.UI.Warn("%v", err)
	}
	if err := state.WriteFileAtomic(marker, []byte("network attachments reconciled\n"), 0o600); err != nil {
		a.UI.Warn("could not record network reconciliation: %v", err)
	}
}

func (a *App) reconcileRunningManagedContainers(ctx context.Context) (bool, error) {
	ids, err := a.Docker.RunningContainerIDsWithLabel(ctx, managedLabel, "true")
	if err != nil {
		return false, err
	}
	sort.Strings(ids)
	changedRouted := false
	var problems []error
	for _, id := range ids {
		changed, err := a.reconcileManagedContainer(ctx, id)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if changed {
			changedRouted = true
		}
	}
	return changedRouted, errors.Join(problems...)
}

func (a *App) reconcileManagedContainer(ctx context.Context, containerID string) (bool, error) {
	labels, err := a.Docker.ContainerLabels(ctx, containerID)
	if err != nil {
		return false, fmt.Errorf("inspect labels for %s: %w", containerID, err)
	}
	if labels[roleLabel] == "proxy" {
		return false, nil
	}
	projectID := labels[projectLabel]
	if projectID == "" {
		projectID = labels[composeProjectLabel]
	}
	serviceID := labels[composeServiceLabel]
	if projectID == "" || serviceID == "" {
		return false, nil
	}
	routed := strings.EqualFold(labels[traefikEnableLabel], "true") &&
		labels[traefikNetworkLabel] == plan.ProxyNetwork
	changed, err := reconcileContainerNetworks(ctx, a.Docker, plan.ProxyNetwork, projectID, serviceID, routed, containerID)
	if err != nil {
		return false, fmt.Errorf("reconcile %s/%s: %w", projectID, serviceID, err)
	}
	return changed && routed, nil
}
