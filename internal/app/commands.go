package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/froeschke/serve/internal/compose"
	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/state"
)

type ConfigReport struct {
	ProjectID  string            `json:"projectId"`
	Root       string            `json:"root"`
	ConfigPath string            `json:"configPath,omitempty"`
	Config     map[string]any    `json:"config"`
	Plan       *plan.RuntimePlan `json:"plan"`
}

func (a *App) ShowConfig(ctx context.Context, target string) (*ConfigReport, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	cfg := c.Config
	cfg.Env = plan.RedactEnvironment(cfg.Env)
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return &ConfigReport{
		ProjectID:  c.Plan.ProjectID,
		Root:       c.Canonical,
		ConfigPath: c.ConfigPath,
		Config:     raw,
		Plan:       c.Plan.Redacted(),
	}, nil
}

type Explanation struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Source string `json:"source"`
}

func (a *App) WhyConfig(ctx context.Context, target string) ([]Explanation, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	source := "detected"
	if c.ConfigPath != "" {
		source = c.ConfigPath
	}
	db := c.Plan.Database.Driver
	if db == "" {
		db = "none"
	}
	dbValue := db
	if c.Plan.Database.Version != "" {
		dbValue += " " + c.Plan.Database.Version
	}
	if c.Plan.Database.Remote {
		dbValue += " (remote)"
	}
	explanations := []Explanation{
		{Key: "framework", Value: c.Plan.Framework, Source: frameworkSource(c.Plan.Framework)},
		{Key: "project", Value: c.Plan.ProjectID, Source: c.Canonical},
		{Key: "domain", Value: c.Plan.Domain, Source: source},
	}
	if c.Plan.Framework == "laravel" {
		explanations = append(explanations,
			Explanation{Key: "php", Value: c.Plan.PHP.Version, Source: phpVersionSource(c.Config, source)},
			Explanation{Key: "php.extensions", Value: strings.Join(c.Plan.PHP.Extensions, ", "), Source: "composer ext-* + Laravel defaults + serve.yaml"},
			Explanation{Key: "queue", Value: enabledWord(c.Plan.Queue.Enabled), Source: c.Plan.Queue.Driver},
			Explanation{Key: "scheduler", Value: enabledWord(c.Plan.Scheduler.Enabled), Source: "Laravel"},
		)
	}
	return append(explanations,
		Explanation{Key: "database", Value: dbValue, Source: databaseSource(c.Config, source)},
		Explanation{Key: "redis", Value: enabledWord(c.Plan.Redis.Enabled), Source: strings.Join(c.Plan.Redis.Reasons, "; ")},
		Explanation{Key: "mailpit", Value: enabledWord(c.Plan.Mailpit.Enabled), Source: source},
		Explanation{Key: "floci", Value: enabledWord(c.Plan.Floci.Enabled), Source: source},
		Explanation{Key: "node", Value: enabledWord(c.Plan.Node.Enabled), Source: c.Plan.Node.PackageManager},
		Explanation{Key: "compose.files", Value: strings.Join(a.composeFiles(c), ", "), Source: "generated + serve.yaml"},
	), nil
}

func frameworkSource(framework string) string {
	if framework == "node" {
		return "package.json dev script"
	}
	return "artisan + composer.json"
}

func phpVersionSource(cfg config.Project, source string) string {
	if cfg.PHP.Version != "" {
		return source
	}
	return "Composer constraints"
}

func databaseSource(cfg config.Project, source string) string {
	if cfg.Services.Database.Driver != "" {
		return source
	}
	return ".env DB_CONNECTION"
}

func enabledWord(v bool) string {
	if v {
		return "enabled"
	}
	return "disabled"
}

func (a *App) ComposeConfig(ctx context.Context, target string) ([]byte, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	if err := a.requireDocker(ctx); err != nil {
		return nil, err
	}
	if err := a.writeGenerated(c); err != nil {
		return nil, err
	}
	out, err := a.Docker.ComposeOutput(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), "config")
	if err != nil {
		return nil, fmt.Errorf("merge Compose configuration: %w", err)
	}
	return compose.Redact(out)
}

func (a *App) DBConnect(ctx context.Context, target string) error {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return err
	}
	if err := a.requireDocker(ctx); err != nil {
		return err
	}
	if !c.Plan.HasService("db") {
		switch c.Plan.Database.Driver {
		case "sqlite":
			return fmt.Errorf("this project uses SQLite at %s; use `serve exec -- php artisan tinker` or a SQLite client on that file", c.Plan.Database.SQLitePath)
		default:
			return errors.New("this environment has no managed database service")
		}
	}
	var command []string
	switch c.Plan.Database.Driver {
	case "postgres":
		command = []string{"sh", "-lc", `PGPASSWORD="$POSTGRES_PASSWORD" psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"`}
	case "mysql":
		command = []string{"sh", "-lc", `MYSQL_PWD="$MYSQL_PASSWORD" mysql -u "$MYSQL_USER" "$MYSQL_DATABASE"`}
	case "mariadb":
		command = []string{"sh", "-lc", `MYSQL_PWD="$MARIADB_PASSWORD" mariadb -u "$MARIADB_USER" "$MARIADB_DATABASE"`}
	default:
		return fmt.Errorf("database driver %q has no interactive client", c.Plan.Database.Driver)
	}
	return a.Docker.ComposeExec(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), "db", true, command...)
}

type DestroyOptions struct {
	Target  string
	Volumes bool
	Yes     bool
}

type DestroyResult struct {
	ProjectID    string `json:"projectId"`
	Volumes      bool   `json:"volumesDeleted"`
	Unregistered bool   `json:"unregistered"`
}

func (a *App) Destroy(ctx context.Context, opts DestroyOptions) (*DestroyResult, error) {
	if !opts.Yes {
		return nil, errors.New("destroy is destructive; re-run with --yes after confirming the project name")
	}
	c, err := a.Resolve(ctx, ResolveOptions{Target: opts.Target, Register: false})
	if err != nil {
		return nil, err
	}
	if c.Created {
		return nil, fmt.Errorf("%s is not registered with Serve", c.Canonical)
	}
	if err := a.requireDocker(ctx); err != nil {
		return nil, err
	}
	if c.Environment.Primary && c.Environment.RepositoryID != "" {
		reg, err := state.LoadRegistry(a.Paths)
		if err != nil {
			return nil, err
		}
		if workspaces := reg.WorkspacesFor(c.Environment.RepositoryID); len(workspaces) > 0 {
			var names []string
			for _, ws := range workspaces {
				names = append(names, ws.Name)
			}
			return nil, fmt.Errorf("refusing to destroy the primary checkout while workspaces exist (%s); remove them first", strings.Join(names, ", "))
		}
	}
	if _, err := os.Stat(c.Plan.ComposePath); err == nil {
		if opts.Volumes {
			if err := a.Docker.ComposeDownVolumes(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), a.composeProfiles(c)...); err != nil {
				return nil, err
			}
		} else if err := a.Docker.ComposeDown(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), a.composeProfiles(c)...); err != nil {
			return nil, err
		}
	}
	if err := os.RemoveAll(a.Paths.ProjectDir(c.Environment.ID)); err != nil {
		return nil, fmt.Errorf("remove generated project files: %w", err)
	}
	if err := state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		reg.RemoveEnvironment(c.Environment.ID)
		return nil
	}); err != nil {
		return nil, err
	}
	return &DestroyResult{ProjectID: c.Plan.ProjectID, Volumes: opts.Volumes, Unregistered: true}, nil
}
