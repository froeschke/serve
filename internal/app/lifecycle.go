package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/dashboard"
	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/proxy"
	"github.com/froeschke/serve/internal/state"
)

type UpOptions struct {
	Target      string
	Build       bool
	AllowRemote bool
	Open        bool
}

type ServiceStatus struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	State   string `json:"state"`
	Health  string `json:"health,omitempty"`
	Status  string `json:"status,omitempty"`
	Exit    int    `json:"exitCode,omitempty"`
	Ports   []int  `json:"publishedPorts,omitempty"`
	Image   string `json:"image,omitempty"`
	Running bool   `json:"running"`
}

type GroupUpMember struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
	Domain    string `json:"domain,omitempty"`
	URL       string `json:"url,omitempty"`
	Workspace bool   `json:"workspace,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

type GroupUpResult struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Members []GroupUpMember `json:"members"`
}

type UpResult struct {
	ProjectID    string            `json:"projectId"`
	Domain       string            `json:"domain"`
	URLs         map[string]string `json:"urls"`
	Services     []ServiceStatus   `json:"services"`
	Diagnostics  []plan.Diagnostic `json:"diagnostics,omitempty"`
	Created      bool              `json:"created"`
	Notes        []string          `json:"notes,omitempty"`
	Certificate  string            `json:"certificate,omitempty"`
	DashboardURL string            `json:"dashboardUrl,omitempty"`
	Group        *GroupUpResult    `json:"group,omitempty"`
}

func (a *App) Up(ctx context.Context, opts UpOptions) (*UpResult, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: opts.Target, Register: true, AllowRemote: opts.AllowRemote})
	if err != nil {
		return nil, err
	}
	selection, err := a.groupStartSelection(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := a.requireDocker(ctx); err != nil {
		return nil, err
	}
	cert, err := a.ensureUpCertificate(ctx)
	if err != nil {
		return nil, err
	}
	a.ensureNetworkMigration(ctx)
	if selection == nil {
		return a.upResolved(ctx, c, opts, cert)
	}
	return a.upGroup(ctx, c, selection, opts, cert)
}

func (a *App) ensureUpCertificate(ctx context.Context) (string, error) {
	cert, err := proxy.New(a.Paths, a.Global, a.Docker).Ensure(ctx)
	if err != nil {
		return "", err
	}
	if !cert.Trusted {
		for _, note := range cert.Notes {
			a.UI.Warn("%s", note)
		}
	}
	return cert.Provider, nil
}

func (a *App) upResolved(ctx context.Context, c *Context, opts UpOptions, certificate string) (*UpResult, error) {
	if c.Adapter != nil {
		if err := c.Adapter.Prepare(ctx, c.Plan); err != nil {
			return nil, err
		}
	}
	if err := proxy.ValidatePlanRoutes(c.Plan); err != nil {
		return nil, err
	}

	if err := a.writeGenerated(c); err != nil {
		return nil, err
	}
	if err := a.Docker.ComposeValidate(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c)); err != nil {
		return nil, fmt.Errorf("generated Compose file is invalid: %w", err)
	}

	if c.Plan.HasService("php") {
		a.UI.Step("Building the PHP image")
		if err := a.Docker.ComposeBuild(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), "php"); err != nil {
			return nil, fmt.Errorf("build the PHP image: %w", err)
		}
	}
	if err := a.bootstrapProject(ctx, c); err != nil {
		return nil, err
	}

	cloneNeeded := !c.Environment.Primary && (c.Environment.CloneStatus == state.ClonePending || c.Environment.CloneStatus == state.CloneFailed)
	if cloneNeeded {
		if err := a.ensureDataServices(ctx, c); err != nil {
			return nil, fmt.Errorf("start workspace data services: %w", err)
		}
		if err := a.cloneWorkspaceData(ctx, c); err != nil {
			return nil, fmt.Errorf("workspace data clone failed; application processes were not started: %w", err)
		}
		if err := a.runPostClone(ctx, c); err != nil {
			_ = a.markClone(ctx, c, state.CloneFailed)
			return nil, fmt.Errorf("post-clone hook failed; application processes were not started: %w", err)
		}

		// Reset removes tracked SQLite files even for an empty workspace.
		if err := a.bootstrapProject(ctx, c); err != nil {
			return nil, err
		}
	}

	a.UI.Step("Starting %s", c.Plan.Domain)
	if err := a.Docker.ComposeUpNoStart(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), opts.Build); err != nil {
		return nil, err
	}
	changedRunning, err := a.syncProjectNetworks(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("configure container networks: %w", err)
	}
	if err := a.Docker.ComposeUp(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), false); err != nil {
		return nil, err
	}
	if err := a.refreshProxyAfterNetworkChange(ctx, changedRunning); err != nil {
		return nil, err
	}

	if err := a.waitReady(ctx, c); err != nil {
		return nil, err
	}
	if err := a.ensurePgvector(ctx, c); err != nil {
		return nil, err
	}
	if c.Plan.Floci.Enabled {
		if err := a.Docker.ComposeRun(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), "floci-init", true, ""); err != nil {
			return nil, fmt.Errorf("bootstrap local S3 bucket: %w", err)
		}
	}

	if err := a.finishBootstrap(ctx, c); err != nil {
		a.UI.Warn("post-start bootstrap failed: %v", err)
	}

	if err := a.markStatus(ctx, c, state.StatusRunning); err != nil {
		return nil, err
	}
	if err := a.snapshotPlan(c); err != nil {
		a.UI.Warn("could not record plan snapshot: %v", err)
	}
	if opts.Open {
		if err := openURL(c.Plan.AppURL()); err != nil {
			a.UI.Warn("could not open browser: %v", err)
		}
	}
	statuses, _ := a.containerStatuses(ctx, c)
	return &UpResult{
		ProjectID:    c.Plan.ProjectID,
		Domain:       c.Plan.Domain,
		URLs:         c.Plan.URLs,
		Services:     statuses,
		Diagnostics:  c.Plan.Diagnostics,
		Created:      c.Created,
		Notes:        c.Notes,
		Certificate:  certificate,
		DashboardURL: dashboard.PublicURL,
	}, nil
}

func (a *App) waitReady(ctx context.Context, c *Context) error {
	for _, svc := range c.Plan.Services {
		if svc.Healthcheck == nil || svc.Healthcheck.Disable || svc.Restart == "no" {
			continue
		}
		timeout := 120 * time.Second
		if svc.Kind == "php" || svc.Kind == "web" {
			timeout = 180 * time.Second
		}
		a.UI.Step("Waiting for %s", svc.ID)
		if err := a.Docker.WaitHealthy(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), svc.ID, timeout); err != nil {
			return err
		}
	}
	return nil
}

type DownOptions struct {
	Target string
}

func (a *App) Down(ctx context.Context, opts DownOptions) (*Context, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: opts.Target, Register: false})
	if err != nil {
		return nil, err
	}
	if c.Created {
		return nil, fmt.Errorf("%s is not registered with Serve; run `serve up` first", c.Canonical)
	}
	if err := a.requireDocker(ctx); err != nil {
		return nil, err
	}
	if _, err := os.Stat(c.Plan.ComposePath); err != nil {
		if err := a.markStatus(ctx, c, state.StatusStopped); err != nil {
			return nil, err
		}
		a.UI.Info("No generated Compose file found; nothing to stop")
		return c, nil
	}
	a.UI.Step("Stopping %s", c.Plan.Domain)
	if err := a.Docker.ComposeDown(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), a.composeProfiles(c)...); err != nil {
		return nil, err
	}
	if err := a.markStatus(ctx, c, state.StatusStopped); err != nil {
		return nil, err
	}
	return c, nil
}

func (a *App) Restart(ctx context.Context, opts UpOptions) (*UpResult, error) {
	if _, err := a.Down(ctx, DownOptions{Target: opts.Target}); err != nil {
		return nil, err
	}
	return a.Up(ctx, opts)
}

func (a *App) RestartService(ctx context.Context, target, service string) error {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return err
	}
	if err := a.requireDocker(ctx); err != nil {
		return err
	}
	a.ensureNetworkMigration(ctx)
	var restartErr error
	if service == "" {
		restartErr = a.Docker.ComposeRestart(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c))
	} else {
		if !c.Plan.HasService(service) {
			return fmt.Errorf("service %q is not part of this environment (available: %s)", service, strings.Join(serviceIDs(c.Plan), ", "))
		}
		restartErr = a.Docker.ComposeRestart(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), service)
	}
	if restartErr != nil {
		return restartErr
	}
	changedRunning, err := a.syncProjectNetworks(ctx, c)
	if err != nil {
		return err
	}
	return a.refreshProxyAfterNetworkChange(ctx, changedRunning)
}

type StatusReport struct {
	ProjectID   string            `json:"projectId"`
	Name        string            `json:"name"`
	Root        string            `json:"root"`
	Domain      string            `json:"domain"`
	URLs        map[string]string `json:"urls"`
	Status      string            `json:"status"`
	Primary     bool              `json:"primary"`
	Workspace   string            `json:"workspace,omitempty"`
	Branch      string            `json:"branch,omitempty"`
	Services    []ServiceStatus   `json:"services"`
	Proxy       proxy.Status      `json:"proxy"`
	Diagnostics []plan.Diagnostic `json:"diagnostics,omitempty"`
	DockerError string            `json:"dockerError,omitempty"`
}

func (a *App) Status(ctx context.Context, target string) (*StatusReport, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	report := &StatusReport{
		ProjectID:   c.Plan.ProjectID,
		Name:        c.Environment.Name,
		Root:        c.Canonical,
		Domain:      c.Plan.Domain,
		URLs:        c.Plan.URLs,
		Status:      c.Environment.Status,
		Primary:     c.Environment.Primary,
		Workspace:   c.Environment.WorkspaceID,
		Branch:      c.Environment.Branch,
		Diagnostics: c.Plan.Diagnostics,
	}
	proxyStatus, proxyErr := proxy.New(a.Paths, a.Global, a.Docker).Status(ctx)
	if proxyErr == nil {
		report.Proxy = proxyStatus
	}
	statuses, err := a.containerStatuses(ctx, c)
	if err != nil {
		report.DockerError = err.Error()
		return report, nil
	}
	report.Services = statuses
	if anyRunning(statuses) {
		report.Status = state.StatusRunning
	}
	return report, nil
}

func (a *App) containerStatuses(ctx context.Context, c *Context) ([]ServiceStatus, error) {
	containers, err := a.Docker.ComposePS(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), true)
	if err != nil {
		return nil, err
	}
	byService := map[string]docker.Container{}
	for _, container := range containers {
		byService[container.Service] = container
	}
	out := make([]ServiceStatus, 0, len(c.Plan.Services)+1)
	for _, svc := range c.Plan.Services {
		var container *docker.Container
		if found, ok := byService[svc.ID]; ok {
			container = &found
		}
		out = append(out, serviceStatusFor(svc.ID, svc.Kind, svc.Image, container))
	}
	if !c.Plan.HasService("tunnel") && fileExists(tunnelOverlayPath(c)) {
		if container, ok := byService["tunnel"]; ok {
			out = append(out, serviceStatusFor("tunnel", "tunnel", "", &container))
		}
	}
	return out, nil
}

func serviceStatusFor(id, kind, image string, container *docker.Container) ServiceStatus {
	status := ServiceStatus{ID: id, Kind: kind, Image: image, State: "stopped"}
	if container == nil {
		return status
	}
	status.State = strings.ToLower(container.State)
	status.Status = container.Status
	status.Health = strings.ToLower(container.Health)
	status.Exit = container.ExitCode
	status.Running = status.State == "running"
	for _, p := range container.Publishers {
		if p.PublishedPort > 0 {
			status.Ports = append(status.Ports, p.PublishedPort)
		}
	}
	return status
}

func anyRunning(statuses []ServiceStatus) bool {
	for _, s := range statuses {
		if s.Running {
			return true
		}
	}
	return false
}

func (a *App) markStatus(ctx context.Context, c *Context, status string) error {
	return state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		env := reg.Environments[c.Environment.ID]
		if env == nil {
			return nil
		}
		env.Status = status
		env.URLs = c.Plan.URLs
		env.Slug = c.Plan.Slug
		env.Domain = c.Plan.Domain
		env.Touch()
		return nil
	})
}

type LogsOptions struct {
	Target   string
	Follow   bool
	Tail     string
	Services []string
}

func (a *App) Logs(ctx context.Context, opts LogsOptions) error {
	c, err := a.Resolve(ctx, ResolveOptions{Target: opts.Target, Register: false})
	if err != nil {
		return err
	}
	if err := a.requireDocker(ctx); err != nil {
		return err
	}
	if len(opts.Services) == 0 {
		opts.Services = nil
	} else {
		for _, svc := range opts.Services {
			if c.Plan.HasService(svc) {
				continue
			}
			// The tunnel is an on-demand overlay service, not part of the plan.
			if svc == "tunnel" && fileExists(tunnelOverlayPath(c)) {
				continue
			}
			return fmt.Errorf("service %q is not part of this environment (available: %s)", svc, strings.Join(serviceIDs(c.Plan), ", "))
		}
	}
	tail := opts.Tail
	if tail == "" {
		tail = "200"
	}
	return a.Docker.ComposeLogs(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), opts.Follow, tail, opts.Services...)
}

func (a *App) Exec(ctx context.Context, target, service string, command []string, tty bool) error {
	if len(command) == 0 {
		return errors.New("exec requires a command, for example: serve exec -- php artisan about")
	}
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return err
	}
	if err := a.requireDocker(ctx); err != nil {
		return err
	}
	if service == "" {
		service = "php"
	}
	if !c.Plan.HasService(service) {
		return fmt.Errorf("service %q is not part of this environment (available: %s)", service, strings.Join(serviceIDs(c.Plan), ", "))
	}
	return a.Docker.ComposeExec(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), service, tty, command...)
}

func (a *App) Open(ctx context.Context, target string) (string, error) {
	return a.OpenService(ctx, target, "app")
}

func (a *App) OpenService(ctx context.Context, target, name string) (string, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return "", err
	}
	url := c.Plan.URLs[name]
	// The Node frontend is keyed by its framework (nuxt, next, ...). Keep the
	// historical "node"/"vite" names usable from scripts and muscle memory.
	if url == "" && c.Plan.Node.Domain != "" && (name == "node" || name == c.Plan.Node.DevServer) {
		url = "https://" + c.Plan.Node.Domain
	}
	if url == "" {
		return "", fmt.Errorf("environment %s has no %q URL (available: %s)", c.Plan.Domain, name, strings.Join(sortedURLNames(c.Plan.URLs), ", "))
	}
	if err := openURL(url); err != nil {
		return url, err
	}
	return url, nil
}

func sortedURLNames(urls map[string]string) []string {
	names := make([]string, 0, len(urls))
	for name := range urls {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type PlanReport struct {
	Plan        *plan.RuntimePlan `json:"plan"`
	Diagnostics []plan.Diagnostic `json:"diagnostics,omitempty"`
}

func (a *App) Plan(ctx context.Context, target string, allowRemote bool) (*PlanReport, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false, AllowRemote: allowRemote})
	if err != nil {
		return nil, err
	}
	return &PlanReport{Plan: c.Plan, Diagnostics: c.Plan.Diagnostics}, nil
}

func serviceIDs(p *plan.RuntimePlan) []string {
	ids := make([]string, 0, len(p.Services))
	for _, svc := range p.Services {
		ids = append(ids, svc.ID)
	}
	return ids
}

func (a *App) snapshotPlan(c *Context) error {
	dir := filepath.Join(a.Paths.SnapshotsDir(), c.Plan.ProjectID)
	data, err := planJSON(c.Plan)
	if err != nil {
		return err
	}
	name := time.Now().UTC().Format("20060102T150405Z") + "-plan.json"
	return state.WriteFileAtomic(filepath.Join(dir, name), data, 0o600)
}
