package app

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/froeschke/serve/internal/dashboard"
	"github.com/froeschke/serve/internal/proxy"
	"github.com/froeschke/serve/internal/state"
)

func (a *App) Dashboard(ctx context.Context) (*dashboard.Report, error) {
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	report := &dashboard.Report{GeneratedAt: time.Now().UTC(), Projects: []dashboard.Project{}}
	proxyStatus, proxyErr := proxy.New(a.Paths, a.Global, a.Docker).Status(ctx)
	if proxyErr == nil {
		report.Proxy = dashboard.Proxy{Running: proxyStatus.Running, Healthy: proxyStatus.Healthy, HTTPSPort: proxyStatus.HTTPSPort}
	}
	dockerErr := a.Docker.Available(ctx)
	if dockerErr != nil {
		report.DockerError = dockerErr.Error()
	}

	envs := make([]*state.Environment, 0, len(reg.Environments))
	for _, env := range reg.Environments {
		if env.Tombstone {
			continue
		}
		envs = append(envs, env)
	}
	sort.SliceStable(envs, func(i, j int) bool {
		if envs[i].Primary != envs[j].Primary {
			return envs[i].Primary
		}
		return envs[i].Name < envs[j].Name
	})

	for _, env := range envs {
		repositoryName := ""
		if repo := reg.Repositories[env.RepositoryID]; repo != nil {
			repositoryName = repo.Name
		}
		groupID := ""
		groupName := ""
		groupWorkspaceID := ""
		if env.Primary {
			if group := reg.GroupForMember(env.ID); group != nil {
				groupID = group.ID
				groupName = group.Name
			}
		} else if gw := reg.GroupWorkspaces[env.GroupWorkspaceID]; gw != nil {
			if group := reg.Groups[gw.GroupID]; group != nil {
				groupID = group.ID
				groupName = group.Name
				groupWorkspaceID = gw.ID
			}
		}
		project := dashboard.Project{
			ID:                  env.ID,
			Name:                env.Name,
			Root:                env.CanonicalRoot,
			Domain:              env.Domain,
			URLs:                env.URLs,
			Status:              env.Status,
			Primary:             env.Primary,
			RepositoryID:        env.RepositoryID,
			RepositoryName:      repositoryName,
			WorkspaceID:         env.WorkspaceID,
			GroupID:             groupID,
			GroupName:           groupName,
			GroupWorkspaceID:    groupWorkspaceID,
			Branch:              env.Branch,
			SourceEnvironmentID: env.SourceEnvironmentID,
			Ownership:           env.Ownership,
			CloneStatus:         env.CloneStatus,
			UpdatedAt:           env.UpdatedAt,
			Services:            []dashboard.Service{},
		}
		c, resolveErr := a.Resolve(ctx, ResolveOptions{Target: env.CanonicalRoot, Register: false})
		if resolveErr != nil {
			project.Error = fmt.Sprintf("resolve project: %v", resolveErr)
			report.Projects = append(report.Projects, project)
			continue
		}
		project.Domain = c.Plan.Domain
		project.URLs = c.Plan.URLs
		if dockerErr == nil {
			if _, statErr := os.Stat(c.Plan.ComposePath); statErr == nil {
				statuses, statusErr := a.containerStatuses(ctx, c)
				if statusErr != nil {
					project.Error = statusErr.Error()
				} else {
					for _, status := range statuses {
						project.Services = append(project.Services, dashboard.Service{
							ID:       status.ID,
							Kind:     status.Kind,
							State:    status.State,
							Health:   status.Health,
							Status:   status.Status,
							Image:    status.Image,
							Running:  status.Running,
							ExitCode: status.Exit,
							Ports:    status.Ports,
						})
						if status.ID != "tunnel" {
							continue
						}
						tunnel := &dashboard.Tunnel{Running: status.Running}
						if status.Running {
							if url, err := a.readTunnelURL(ctx, c); err == nil {
								tunnel.URL = url
								if project.URLs == nil {
									project.URLs = map[string]string{}
								}
								project.URLs["tunnel"] = url
							}
						}
						project.Tunnel = tunnel
					}
					if anyRunning(statuses) {
						project.Status = state.StatusRunning
					} else if project.Status == state.StatusRunning {
						project.Status = state.StatusStopped
					}
				}
			}
		}
		if project.Status == "" {
			project.Status = state.StatusStopped
		}
		report.Projects = append(report.Projects, project)
	}
	return report, nil
}
