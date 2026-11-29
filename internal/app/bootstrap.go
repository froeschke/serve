package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/env"
	"github.com/froeschke/serve/internal/toolconfig"
)

func (a *App) bootstrapProject(ctx context.Context, c *Context) error {
	if c.Plan.Framework == "laravel" {
		// Runtime overrides are ignored while Laravel's cached config exists.
		_ = os.Remove(filepath.Join(c.Root, "bootstrap", "cache", "config.php"))
	}
	if c.Plan.Database.Driver == "sqlite" && c.Plan.Database.SQLitePath != "" {
		path := filepath.Join(c.Root, filepath.FromSlash(c.Plan.Database.SQLitePath))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("create SQLite directory: %w", err)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil && !os.IsExist(err) {
			return fmt.Errorf("create SQLite database %s: %w", path, err)
		}
		if err == nil {
			_ = f.Close()
		}
	}

	if c.Plan.Framework == "laravel" {
		// A user may have removed .env after the adapter originally created it.
		if _, err := os.Stat(filepath.Join(c.Root, ".env")); os.IsNotExist(err) {
			if _, err := env.CopyIfAbsent(filepath.Join(c.Root, ".env.example"), filepath.Join(c.Root, ".env")); err != nil {
				a.UI.Warn("could not create .env: %v", err)
			}
		}
	}

	if _, err := os.Stat(filepath.Join(c.Root, "vendor", "autoload.php")); err == nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(c.Root, "composer.json")); err != nil {
		return nil
	}
	a.UI.Step("Installing Composer dependencies")
	user := fmt.Sprintf("%d:%d", c.Plan.UID, c.Plan.GID)
	cfg := toolconfig.Composer(homeDir())
	err := a.Docker.ComposeRunWith(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "php", true,
		docker.RunOptions{User: user, Env: cfg.Env, Volumes: cfg.VolumeSpecs()},
		"composer", "install", "--no-interaction", "--prefer-dist", "--no-progress")
	if err != nil {
		return fmt.Errorf("composer install failed: %w\nfix: run `serve exec -- composer install` to see the full output", err)
	}
	return nil
}

func (a *App) finishBootstrap(ctx context.Context, c *Context) error {
	if c.Plan.Framework != "laravel" {
		return nil
	}
	link := filepath.Join(c.Root, "public", "storage")
	if _, err := os.Lstat(link); err == nil {
		return nil
	}
	target := filepath.Join(c.Root, "storage", "app", "public")
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	user := fmt.Sprintf("%d:%d", c.Plan.UID, c.Plan.GID)
	if err := a.Docker.ComposeExecUser(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "php", user,
		"php", "artisan", "storage:link"); err != nil {
		if strings.Contains(err.Error(), "already exists") {
			return nil
		}
		return fmt.Errorf("php artisan storage:link: %w", err)
	}
	return nil
}
