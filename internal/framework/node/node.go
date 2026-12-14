// Package node adapts standalone Node frontend repositories as single-service
// Serve projects.
package node

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/froeschke/serve/internal/env"
	"github.com/froeschke/serve/internal/framework"
	servenode "github.com/froeschke/serve/internal/node"
	"github.com/froeschke/serve/internal/plan"
)

const ID = "node"

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) ID() string { return ID }

// Detect claims repositories that run a standalone Node dev server. Laravel
// roots are skipped: they are handled by the Laravel adapter, which owns
// Vite and any nested frontend directories.
func (a *Adapter) Detect(ctx context.Context, root string) (bool, error) {
	if _, err := os.Stat(filepath.Join(root, "artisan")); err == nil {
		return false, nil
	}
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return false, nil
	}
	det, err := servenode.Detect(root, data, "", "")
	if err != nil {
		return false, fmt.Errorf("inspect package.json: %w", err)
	}
	return det.Present && det.DevServer == servenode.DevServerNode, nil
}

func (a *Adapter) Inspect(ctx context.Context, root string, files framework.ProjectFiles) (framework.Requirements, error) {
	req := framework.Requirements{Framework: ID}
	if files.PackageJSON == nil {
		return req, fmt.Errorf("package.json is missing")
	}
	det, err := servenode.Detect(root, files.PackageJSON, "", "")
	if err != nil {
		return req, err
	}
	if det.DevServer != servenode.DevServerNode {
		return req, fmt.Errorf("the dev script runs Vite at the project root; Serve's Vite integration belongs to Laravel projects — add a framework dev script (for example `nuxt dev`) or set framework: laravel")
	}
	if !det.HasScript {
		return req, fmt.Errorf("package.json has no dev script")
	}
	req.Node = det
	req.Node.Directory = files.NodeDirectory
	if servenode.Lockfile(root, det.PackageManager) == "" {
		req.Diagnostics = append(req.Diagnostics, plan.Diagnostic{
			Level:   plan.LevelInfo,
			Code:    "node-lockfile-missing",
			Message: fmt.Sprintf("no %s lockfile found; dependency installation may resolve newer versions", det.PackageManager),
			Fix:     "commit the lockfile for reproducible environments",
		})
	}
	return req, nil
}

// An existing .env is never touched; a missing one is copied from
// .env.example once.
func (a *Adapter) Prepare(ctx context.Context, p *plan.RuntimePlan) error {
	root := p.Root
	example := filepath.Join(root, ".env.example")
	target := filepath.Join(root, ".env")
	if _, err := os.Stat(target); os.IsNotExist(err) {
		if _, statErr := os.Stat(example); statErr == nil {
			if _, err := env.CopyIfAbsent(example, target); err != nil {
				return fmt.Errorf("create .env from .env.example: %w", err)
			}
		}
	}
	return nil
}
