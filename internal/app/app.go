package app

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/froeschke/serve/internal/compose"
	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/framework"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/state"
)

type UI interface {
	Step(format string, args ...any)
	Info(format string, args ...any)
	Warn(format string, args ...any)
	Success(format string, args ...any)
	Printf(format string, args ...any)
	JSONEnabled() bool
	EmitJSON(value any) error
}

type App struct {
	Paths  state.Paths
	Global config.Global
	Docker *docker.CLI
	UI     UI
	Stdout io.Writer
	Stderr io.Writer
}

func New(stdout, stderr io.Writer, ui UI) (*App, error) {
	paths, err := state.Default()
	if err != nil {
		return nil, err
	}
	global, err := config.LoadGlobal(paths.GlobalConfig())
	if err != nil {
		return nil, err
	}
	return &App{
		Paths:  paths,
		Global: global,
		Docker: docker.New(stderr, stderr),
		UI:     ui,
		Stdout: stdout,
		Stderr: stderr,
	}, nil
}

type Context struct {
	Root         string
	Canonical    string
	Config       config.Project
	ConfigPath   string
	Environment  *state.Environment
	Repository   *state.Repository
	Adapter      framework.FrameworkAdapter
	Plan         *plan.RuntimePlan
	AllowRemote  bool
	Created      bool
	Notes        []string
	ComposeFiles []string
}

func (c *Context) URL(name string) string {
	if c.Plan == nil {
		return ""
	}
	return c.Plan.URLs[name]
}

func (a *App) requireDocker(ctx context.Context) error {
	if err := a.Docker.Available(ctx); err != nil {
		return fmt.Errorf("%w\nfix: start Docker and run `serve doctor`", err)
	}
	return nil
}

func (a *App) writeGenerated(c *Context) error {
	if err := a.Paths.Ensure(); err != nil {
		return err
	}
	projectDir, err := a.Paths.EnsureProject(c.Environment.ID)
	if err != nil {
		return err
	}
	_ = projectDir
	if c.Plan.Generated["php-dockerfile"] != "" && c.Config.PHP.Dockerfile == "" {
		if err := writePHPDockerfile(c); err != nil {
			return err
		}
	}
	if err := writeSupportFiles(c); err != nil {
		return err
	}
	data, err := compose.RenderProject(c.Plan)
	if err != nil {
		return err
	}
	if err := state.WriteFileAtomic(c.Plan.ComposePath, data, 0o600); err != nil {
		return fmt.Errorf("write generated compose file: %w", err)
	}
	c.ComposeFiles = append([]string{c.Plan.ComposePath}, c.Config.ComposeFiles(c.Root)...)
	return nil
}

func openURL(url string) error {
	if url == "" {
		return fmt.Errorf("no URL available")
	}
	switch {
	case isCommand("open"):
		return runDetached("open", url)
	case isCommand("xdg-open"):
		return runDetached("xdg-open", url)
	default:
		return nil
	}
}

func OpenURL(url string) error { return openURL(url) }

func isCommand(name string) bool {
	_, err := os.Stat("/usr/bin/" + name)
	if err == nil {
		return true
	}
	_, err = lookPath(name)
	return err == nil
}
