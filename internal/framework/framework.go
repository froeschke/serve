package framework

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/froeschke/serve/internal/composer"
	"github.com/froeschke/serve/internal/env"
	"github.com/froeschke/serve/internal/node"
	"github.com/froeschke/serve/internal/plan"
)

type ProjectFiles struct {
	Root             string
	NodeDirectory    string
	Artisan          bool
	ComposerJSON     []byte
	ComposerLock     []byte
	PackageJSON      []byte
	Env              map[string]string
	EnvExists        bool
	EnvExample       map[string]string
	EnvExampleExists bool
}

func LoadFiles(root, nodeDirectory string) (ProjectFiles, error) {
	f := ProjectFiles{Root: root, Env: map[string]string{}, EnvExample: map[string]string{}}
	if _, err := os.Stat(filepath.Join(root, "artisan")); err == nil {
		f.Artisan = true
	}
	var err error
	if f.ComposerJSON, err = os.ReadFile(filepath.Join(root, "composer.json")); err != nil && !os.IsNotExist(err) {
		return f, fmt.Errorf("read composer.json: %w", err)
	}
	if f.ComposerLock, err = os.ReadFile(filepath.Join(root, "composer.lock")); err != nil && !os.IsNotExist(err) {
		return f, fmt.Errorf("read composer.lock: %w", err)
	}
	f.NodeDirectory, err = node.Locate(root, nodeDirectory)
	if err != nil {
		return f, err
	}
	nodeRoot := root
	if f.NodeDirectory != "" {
		nodeRoot = filepath.Join(root, f.NodeDirectory)
	}
	if f.PackageJSON, err = os.ReadFile(filepath.Join(nodeRoot, "package.json")); err != nil && !os.IsNotExist(err) {
		return f, fmt.Errorf("read package.json: %w", err)
	}
	if f.Env, f.EnvExists, err = env.ParseFile(filepath.Join(root, ".env")); err != nil {
		return f, err
	}
	if f.EnvExample, f.EnvExampleExists, err = env.ParseFile(filepath.Join(root, ".env.example")); err != nil {
		return f, err
	}
	return f, nil
}

type DatabaseRequirement struct {
	Driver   string
	Version  string
	Database string
	URL      string
	Host     string
	Remote   bool
	Explicit bool
	Pgvector bool
	Source   string
}

type RedisRequirement struct {
	Used    bool
	Reasons []string
}

type QueueRequirement struct {
	Connection string
	Async      bool
	Horizon    bool
	Command    string
	Source     string
}

type Requirements struct {
	Framework      string
	LaravelVersion string
	PHPConstraints []composer.Constraint
	PHPExtensions  []string
	Node           node.Detection
	Database       DatabaseRequirement
	Redis          RedisRequirement
	Queue          QueueRequirement
	Scheduler      bool
	S3             bool
	AppKeyPresent  bool
	StorageLink    bool
	Diagnostics    []plan.Diagnostic
}

type FrameworkAdapter interface {
	ID() string
	Detect(ctx context.Context, root string) (bool, error)
	Inspect(ctx context.Context, root string, files ProjectFiles) (Requirements, error)
	Prepare(ctx context.Context, p *plan.RuntimePlan) error
}

type Registry struct {
	adapters []FrameworkAdapter
}

func NewRegistry(adapters ...FrameworkAdapter) *Registry { return &Registry{adapters: adapters} }

func (r *Registry) Detect(ctx context.Context, root string) (FrameworkAdapter, error) {
	for _, a := range r.adapters {
		ok, err := a.Detect(ctx, root)
		if err != nil {
			return nil, err
		}
		if ok {
			return a, nil
		}
	}
	return nil, fmt.Errorf("no supported framework detected in %s (Serve currently supports conventional Laravel projects)", root)
}

func (r *Registry) ByID(id string) (FrameworkAdapter, bool) {
	for _, a := range r.adapters {
		if a.ID() == id {
			return a, true
		}
	}
	return nil, false
}
