package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"

	"github.com/froeschke/serve/internal/dashboard"
	"github.com/froeschke/serve/internal/proxy"
	"github.com/froeschke/serve/internal/state"
)

type PoweroffProject struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
	Domain    string `json:"domain"`
	Stopped   bool   `json:"stopped"`
	Error     string `json:"error,omitempty"`
}

type PoweroffResult struct {
	Projects  []PoweroffProject `json:"projects"`
	Proxy     bool              `json:"proxyStopped"`
	Dashboard bool              `json:"dashboardStopped"`
	Errors    []string          `json:"errors,omitempty"`
}

// Poweroff stops every Serve-managed environment, the shared Traefik proxy and
// the dashboard process. Generated files, registry entries and data volumes are
// preserved, so `serve up` can start everything again.
func (a *App) Poweroff(ctx context.Context) (*PoweroffResult, error) {
	result := &PoweroffResult{Projects: []PoweroffProject{}}
	var problems []error

	reg, regErr := state.LoadRegistry(a.Paths)
	if regErr != nil {
		problems = append(problems, regErr)
		result.Errors = append(result.Errors, regErr.Error())
	}

	if err := a.requireDocker(ctx); err != nil {
		problems = append(problems, err)
		result.Errors = append(result.Errors, err.Error())
	} else if regErr == nil {
		envs := make([]*state.Environment, 0, len(reg.Environments))
		for _, env := range reg.Environments {
			if !env.Tombstone {
				envs = append(envs, env)
			}
		}
		sort.SliceStable(envs, func(i, j int) bool {
			if envs[i].Primary != envs[j].Primary {
				return envs[i].Primary
			}
			return envs[i].Name < envs[j].Name
		})

		stopped := map[string]bool{}
		for _, env := range envs {
			project := PoweroffProject{ProjectID: env.ID, Name: env.Name, Domain: env.Domain}
			projectDir := a.Paths.ProjectDir(env.ID)
			// The generated Compose file is all `docker compose down` needs:
			// containers are matched by the Compose project label, so user
			// overlays and the original checkout are not required.
			composePath := filepath.Join(projectDir, "compose.yaml")
			if !fileExists(composePath) {
				project.Stopped = true
				stopped[env.ID] = true
				result.Projects = append(result.Projects, project)
				continue
			}
			files := []string{composePath}
			var profiles []string
			if overlay := filepath.Join(projectDir, tunnelOverlayName); fileExists(overlay) {
				files = append(files, overlay)
				profiles = []string{"tunnel"}
			}
			composeProject := env.ComposeProject
			if composeProject == "" {
				composeProject = env.ID
			}
			a.UI.Step("Stopping %s", poweroffName(env))
			if err := a.Docker.ComposeDown(ctx, projectDir, composeProject, files, profiles...); err != nil {
				project.Error = err.Error()
				problems = append(problems, fmt.Errorf("stop %s: %w", poweroffName(env), err))
				result.Errors = append(result.Errors, project.Error)
			} else {
				project.Stopped = true
				stopped[env.ID] = true
			}
			result.Projects = append(result.Projects, project)
		}

		if len(stopped) > 0 {
			if err := state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
				for id := range stopped {
					if env := reg.Environments[id]; env != nil {
						env.Status = state.StatusStopped
						env.Touch()
					}
				}
				return nil
			}); err != nil {
				problems = append(problems, err)
				result.Errors = append(result.Errors, err.Error())
			}
		}
	}

	a.UI.Step("Stopping the shared proxy")
	if err := proxy.New(a.Paths, a.Global, a.Docker).Stop(ctx); err != nil {
		problems = append(problems, err)
		result.Errors = append(result.Errors, err.Error())
	} else {
		result.Proxy = true
	}
	pidFile := filepath.Join(a.Paths.StateDir, "dashboard", "dashboard.pid")
	result.Dashboard = !dashboard.Status(dashboard.DefaultPort, pidFile).Running

	if len(problems) > 0 {
		return result, errors.Join(problems...)
	}
	return result, nil
}

func poweroffName(env *state.Environment) string {
	switch {
	case env.Domain != "":
		return env.Domain
	case env.Name != "":
		return env.Name
	default:
		return env.ID
	}
}
