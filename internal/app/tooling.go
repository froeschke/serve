package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/project"
	"github.com/froeschke/serve/internal/services"
	"github.com/froeschke/serve/internal/toolconfig"
)

func (a *App) Composer(ctx context.Context, target string, args []string) error {
	if len(args) == 0 {
		return errors.New("composer requires arguments, for example: serve composer install")
	}
	target = toolTarget(target)
	canonical, err := project.Canonical(target)
	if err != nil {
		return err
	}
	c, resolveErr := a.Resolve(ctx, ResolveOptions{Target: canonical, Register: false})
	if resolveErr == nil && c.Plan.HasService("php") && hasProjectMarker(canonical, "composer.json", "artisan") {
		if err := a.ensureToolProject(ctx, c, "php"); err != nil {
			return err
		}
		cfg := toolconfig.Composer(homeDir())
		return a.Docker.ComposeRunWith(ctx,
			a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c),
			"php", true,
			runOptions(c, cfg),
			append([]string{"composer"}, args...)...)
	}
	return a.runStandaloneTool(ctx, services.ComposerImage, canonical, toolconfig.Composer(homeDir()), "composer", args...)
}

func (a *App) Npm(ctx context.Context, target string, args []string) error {
	if len(args) == 0 {
		return errors.New("npm requires arguments, for example: serve npm install")
	}
	target = toolTarget(target)
	canonical, err := project.Canonical(target)
	if err != nil {
		return err
	}
	c, resolveErr := a.Resolve(ctx, ResolveOptions{Target: canonical, Register: false})
	if resolveErr == nil && c.Plan.Node.Enabled && c.Plan.HasService("node") {
		if err := a.ensureToolProject(ctx, c, "node"); err != nil {
			return err
		}

		// The planned node service already mounts the host npm/Yarn files.
		opts := runOptions(c, toolconfig.Config{Env: toolconfig.Node(homeDir()).Env})
		if c.Plan.Node.Directory != "" {
			opts.Workdir = "/app/" + filepath.ToSlash(c.Plan.Node.Directory)
		}
		return a.Docker.ComposeRunWith(ctx,
			a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c),
			"node", true, opts,
			append([]string{"npm"}, args...)...)
	}
	image, err := services.NodeImage(a.Global.Node.Version)
	if err != nil {
		return err
	}
	return a.runStandaloneTool(ctx, image, canonical, toolconfig.Node(homeDir()), "npm", args...)
}

func runOptions(c *Context, cfg toolconfig.Config) docker.RunOptions {
	return docker.RunOptions{
		User:    fmt.Sprintf("%d:%d", c.Plan.UID, c.Plan.GID),
		Env:     cfg.Env,
		Volumes: cfg.VolumeSpecs(),
	}
}

func (a *App) ensureToolProject(ctx context.Context, c *Context, service string) error {
	if err := a.requireDocker(ctx); err != nil {
		return err
	}
	if err := a.writeGenerated(c); err != nil {
		return err
	}
	svc := c.Plan.Service(service)
	if svc == nil {
		return fmt.Errorf("the runtime plan has no %s service", service)
	}
	if svc.Build {
		if exists, err := a.Docker.ImageExists(ctx, svc.Image); err == nil && exists {
			return nil
		}
		if err := a.Docker.ComposeBuild(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), service); err != nil {
			return fmt.Errorf("build the %s image: %w", service, err)
		}
	}
	return nil
}

func (a *App) runStandaloneTool(ctx context.Context, image, workdir string, cfg toolconfig.Config, command string, args ...string) error {
	if image == "" {
		return errors.New("no container image is available for this tool")
	}
	if _, err := os.Stat(workdir); err != nil {
		return fmt.Errorf("workspace %s: %w", workdir, err)
	}
	if err := a.requireDocker(ctx); err != nil {
		return err
	}
	argv := []string{"run", "--rm", "-i"}
	if isTerminal() {
		argv = append(argv, "-t")
	}
	argv = append(argv,
		"--user", fmt.Sprintf("%d:%d", currentUID(), currentGID()),
		"-v", workdir+":/app",
		"-w", "/app",
	)
	keys := make([]string, 0, len(cfg.Env))
	for key := range cfg.Env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		argv = append(argv, "-e", key+"="+cfg.Env[key])
	}
	argv = append(argv, cfg.VolumeArgs()...)
	argv = append(argv, image, command)
	argv = append(argv, args...)
	return a.Docker.Interactive(ctx, argv...)
}

func isTerminal() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Clean(home)
}

func toolTarget(target string) string {
	if target == "" {
		return "."
	}
	return target
}

func hasProjectMarker(root string, names ...string) bool {
	for _, name := range names {
		if info, err := os.Stat(filepath.Join(root, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}
