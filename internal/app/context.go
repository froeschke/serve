package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/framework"
	"github.com/froeschke/serve/internal/framework/laravel"
	nodeframework "github.com/froeschke/serve/internal/framework/node"
	"github.com/froeschke/serve/internal/git"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/project"
	"github.com/froeschke/serve/internal/services"
	"github.com/froeschke/serve/internal/state"
)

type ResolveOptions struct {
	Target      string
	Register    bool
	AllowRemote bool
}

func (a *App) Resolve(ctx context.Context, opts ResolveOptions) (*Context, error) {
	target := opts.Target
	if target == "" {
		target = "."
	}
	root, err := project.Discover(target)
	if err != nil {
		return nil, err
	}
	canonical, err := project.Canonical(root)
	if err != nil {
		return nil, err
	}
	cfg, cfgPath, err := config.LoadProject(canonical)
	if err != nil {
		return nil, err
	}
	repo, _ := git.Inspect(ctx, canonical)

	var env *state.Environment
	var repoRecord *state.Repository
	var created bool
	var notes []string

	allocate := func(reg *state.Registry) error {
		env, repoRecord, created, notes, err = allocateEnvironment(ctx, reg, canonical, cfg, repo)
		return err
	}
	if opts.Register {
		if err := state.WithRegistry(ctx, a.Paths, allocate); err != nil {
			return nil, err
		}
	} else {
		reg, err := state.LoadRegistry(a.Paths)
		if err != nil {
			return nil, err
		}
		if err := allocate(reg); err != nil {
			return nil, err
		}
	}

	if !env.Primary && created && env.SourceEnvironmentID != "" {
		if opts.Register {
			// Cloned encrypted data needs the source environment's key.
			_ = state.CopySecret(a.Paths, env.SourceEnvironmentID, env.ID, "app-key")
			a.copySourceEnvIfAbsent(ctx, env)
		}
	}
	c, err := a.buildContext(ctx, canonical, cfg, cfgPath, env, repoRecord, repo, opts.AllowRemote, opts.Register)
	if err != nil {
		return nil, err
	}
	c.Created = created
	c.Notes = append(c.Notes, notes...)
	for _, note := range notes {
		c.Plan.Diagnostics = append(c.Plan.Diagnostics, plan.Diagnostic{
			Level: plan.LevelWarn, Code: "domain-collision", Message: note,
		})
	}

	if opts.Register {
		if err := a.persistContext(ctx, c); err != nil {
			if created {
				_ = state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
					reg.RemoveEnvironment(env.ID)
					return nil
				})
			}
			return nil, err
		}
	}
	return c, nil
}

func allocateEnvironment(ctx context.Context, reg *state.Registry, canonical string, cfg config.Project, repo *git.Repo) (*state.Environment, *state.Repository, bool, []string, error) {
	if existing := reg.EnvironmentByRoot(canonical); existing != nil {
		return existing, repoFor(reg, existing.RepositoryID), false, nil, nil
	}
	if repo != nil && repo.Bare {
		return nil, nil, false, nil, fmt.Errorf("%s is a bare Git repository; run Serve from a worktree", canonical)
	}
	if repo != nil && repo.IsWorktree() {
		return adoptWorkspace(ctx, reg, canonical, cfg, repo)
	}
	return registerPrimary(ctx, reg, canonical, cfg, repo)
}

func registerPrimary(ctx context.Context, reg *state.Registry, canonical string, cfg config.Project, repo *git.Repo) (*state.Environment, *state.Repository, bool, []string, error) {
	id := project.ID(canonical)
	if existing := reg.FindEnvironmentByID(id); existing != nil && existing.CanonicalRoot != canonical {
		return nil, nil, false, nil, fmt.Errorf("project ID %s collides with %s", id, existing.CanonicalRoot)
	}
	slug := project.Slugify(filepath.Base(canonical))
	if cfg.Name != "" {
		slug = project.Slugify(cfg.Name)
	}
	var notes []string
	domain := cfg.Domain
	if domain == "" {
		domain = domainFor(slug)
	}
	if owner := reg.EnvironmentByDomain(domain); owner != nil && owner.ID != id {
		alt := domainFor(slug + "-" + project.Hash(canonical)[:4])
		notes = append(notes, fmt.Sprintf("domain %s is reserved by %s; using %s instead", domain, owner.Name, alt))
		domain = alt
	}
	now := time.Now().UTC()
	env := &state.Environment{
		ID:             id,
		Name:           slug,
		Slug:           slug,
		Root:           canonical,
		CanonicalRoot:  canonical,
		Primary:        true,
		Domain:         domain,
		ComposeProject: id,
		Status:         state.StatusStopped,
		CreatedAt:      now,
		UpdatedAt:      now,
		URLs:           map[string]string{},
	}
	if repo != nil {
		repoRecord := reg.RepositoryByCommonDir(repo.CommonDir)
		if repoRecord == nil {
			repoID := "repo-" + project.Hash(repo.CommonDir)[:8]
			repoRecord = &state.Repository{
				ID:                   repoID,
				PrimaryEnvironmentID: id,
				CommonDir:            repo.CommonDir,
				GitRoot:              repo.Root,
				Name:                 filepath.Base(repo.Root),
				Slug:                 slug,
				CreatedAt:            now,
			}
			reg.Repositories[repoID] = repoRecord
		} else if repoRecord.PrimaryEnvironmentID != "" && repoRecord.PrimaryEnvironmentID != id {
			return nil, nil, false, nil, fmt.Errorf("repository already has primary environment %s; run Serve from %s", repoRecord.PrimaryEnvironmentID, reg.Environments[repoRecord.PrimaryEnvironmentID].Root)
		}
		env.RepositoryID = repoRecord.ID
		env.AppRelativePath, _ = git.RelativeAppPath(repo.Root, canonical)
		env.Branch, _ = repo.Branch(ctx)
		env.BaseCommit, _ = repo.Head(ctx)
	}
	reg.Environments[id] = env
	if err := reg.ReserveDomain(domain, id); err != nil {
		return nil, nil, false, nil, err
	}
	return env, envRepository(reg, env), true, notes, nil
}

func adoptWorkspace(ctx context.Context, reg *state.Registry, canonical string, cfg config.Project, repo *git.Repo) (*state.Environment, *state.Repository, bool, []string, error) {
	repoRecord := reg.RepositoryByCommonDir(repo.CommonDir)
	if repoRecord == nil {
		return nil, nil, false, nil, fmt.Errorf("this is a Git worktree but its primary project is not registered; run `serve up` in the primary checkout first, or create the workspace with `serve workspace create`")
	}
	primary := reg.Environments[repoRecord.PrimaryEnvironmentID]
	if primary == nil {
		return nil, nil, false, nil, fmt.Errorf("repository group %s has no primary environment record", repoRecord.ID)
	}
	id := project.WorkspaceID(canonical)
	if existing := reg.FindEnvironmentByID(id); existing != nil {
		if existing.Tombstone {
			existing.Tombstone = false
			existing.Status = state.StatusStopped
			existing.Touch()
		}
		return existing, repoRecord, false, nil, nil
	}
	name := workspaceName(ctx, repo, canonical, primary)
	if other := reg.WorkspaceByName(repoRecord.ID, name); other != nil {
		name = project.Slugify(name + "-" + project.Hash(canonical)[:4])
	}
	slug := domainLabel(primary.Slug + "-" + name)
	var notes []string
	domain := domainFor(slug)
	if owner := reg.EnvironmentByDomain(domain); owner != nil && owner.ID != id {
		slug = domainLabel(primary.Slug + "-" + name + "-" + project.Hash(canonical)[:4])
		domain = domainFor(slug)
		notes = append(notes, fmt.Sprintf("workspace domain collided; using %s", domain))
	}
	branch, _ := repo.Branch(ctx)
	head, _ := repo.Head(ctx)
	now := time.Now().UTC()
	env := &state.Environment{
		ID:                  id,
		RepositoryID:        repoRecord.ID,
		WorkspaceID:         name,
		Name:                name,
		Slug:                slug,
		Root:                canonical,
		CanonicalRoot:       canonical,
		AppRelativePath:     relativeAppPath(repo, canonical),
		Primary:             false,
		Domain:              domain,
		ComposeProject:      id,
		Branch:              branch,
		BaseCommit:          head,
		SourceEnvironmentID: primary.ID,
		Ownership:           state.OwnedExternally,
		CloneStatus:         state.ClonePending,
		ClonePolicy:         "copy",
		Status:              state.StatusStopped,
		CreatedAt:           now,
		UpdatedAt:           now,
		URLs:                map[string]string{},
	}
	reg.Environments[id] = env
	if err := reg.ReserveDomain(domain, id); err != nil {
		return nil, nil, false, nil, err
	}
	return env, repoRecord, true, notes, nil
}

func workspaceName(ctx context.Context, repo *git.Repo, canonical string, primary *state.Environment) string {
	base := project.Slugify(filepath.Base(canonical))
	prefix := primary.Slug + "-"
	if strings.HasPrefix(base, prefix) && len(base) > len(prefix) {
		base = strings.TrimPrefix(base, prefix)
	}
	branch, _ := repo.Branch(ctx)
	if branch != "" {
		last := branch
		if i := strings.LastIndex(branch, "/"); i >= 0 {
			last = branch[i+1:]
		}
		if last != "" && last != "main" && last != "master" && base == project.Slugify(filepath.Base(canonical)) {
			base = project.Slugify(last)
		}
	}
	if base == "" {
		base = "workspace"
	}
	if len(base) > 28 {
		base = strings.Trim(base[:28], "-")
	}
	return base
}

func relativeAppPath(repo *git.Repo, appRoot string) string {
	rel, err := git.RelativeAppPath(repo.Root, appRoot)
	if err != nil {
		return ""
	}
	return rel
}

func repoFor(reg *state.Registry, repoID string) *state.Repository {
	if repoID == "" {
		return nil
	}
	return reg.Repositories[repoID]
}

func envRepository(reg *state.Registry, env *state.Environment) *state.Repository {
	if env.RepositoryID == "" {
		return nil
	}
	return reg.Repositories[env.RepositoryID]
}

func domainLabel(slug string) string {
	slug = project.Slugify(slug)
	if len(slug) > 53 {
		slug = strings.Trim(slug[:53], "-")
	}
	return slug
}

func domainFor(slug string) string {
	slug = domainLabel(slug)
	if slug == "" {
		slug = "serve"
	}
	return slug + ".localhost"
}

func (a *App) buildContext(ctx context.Context, canonical string, cfg config.Project, cfgPath string, env *state.Environment, repoRecord *state.Repository, repo *git.Repo, allowRemote bool, register bool) (*Context, error) {
	files, err := framework.LoadFiles(canonical, cfg.Node.Directory)
	if err != nil {
		return nil, err
	}
	registry := framework.NewRegistry(laravel.New(), nodeframework.New())
	var adapter framework.FrameworkAdapter
	if cfg.Framework != "" {
		found, ok := registry.ByID(cfg.Framework)
		if !ok {
			return nil, fmt.Errorf("framework %q is not supported", cfg.Framework)
		}
		okDetect, err := found.Detect(ctx, canonical)
		if err != nil {
			return nil, err
		}
		if !okDetect {
			switch found.ID() {
			case nodeframework.ID:
				return nil, fmt.Errorf("framework: node was requested but %s does not look like a standalone Node frontend (package.json with a dev-server script at the root)", canonical)
			default:
				return nil, fmt.Errorf("framework: %s was requested but %s does not look like a Laravel application (missing artisan or laravel/framework)", cfg.Framework, canonical)
			}
		}
		adapter = found
	} else {
		adapter, err = registry.Detect(ctx, canonical)
		if err != nil {
			return nil, err
		}
	}
	req, err := adapter.Inspect(ctx, canonical, files)
	if err != nil {
		return nil, fmt.Errorf("inspect %s project: %w", adapter.ID(), err)
	}
	secrets, err := state.LoadSecrets(a.Paths, env.ID)
	if err != nil {
		return nil, err
	}
	// Planning and status must not persist generated credentials.
	secrets.ReadOnly = !register
	baseEnv := files.Env
	if !files.EnvExists && files.EnvExampleExists {
		baseEnv = files.EnvExample
	}
	runtimePlan, err := services.BuildPlan(services.Options{
		Root:         canonical,
		ProjectID:    env.ID,
		RepositoryID: env.RepositoryID,
		WorkspaceID:  env.WorkspaceID,
		Slug:         env.Slug,
		Domain:       env.Domain,
		Primary:      env.Primary,
		Config:       cfg,
		Global:       a.Global,
		Requirements: req,
		Paths:        a.Paths,
		Secrets:      secrets,
		UID:          currentUID(),
		GID:          currentGID(),
		BaseEnv:      baseEnv,
		AllowRemote:  allowRemote,
	})
	if err != nil {
		return nil, err
	}
	if !env.Primary && env.CloneStatus == state.ClonePending {
		runtimePlan.Diagnostics = append(runtimePlan.Diagnostics, plan.Diagnostic{
			Level:   plan.LevelInfo,
			Code:    "workspace-clone-pending",
			Message: "workspace data will be cloned from the primary environment before application processes start",
		})
	}
	return &Context{
		Root:        canonical,
		Canonical:   canonical,
		Config:      cfg,
		ConfigPath:  cfgPath,
		Environment: env,
		Repository:  repoRecord,
		Adapter:     adapter,
		Plan:        runtimePlan,
		AllowRemote: allowRemote,
	}, nil
}

func (a *App) persistContext(ctx context.Context, c *Context) error {
	return state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		env := reg.Environments[c.Environment.ID]
		if env == nil {
			reg.Environments[c.Environment.ID] = c.Environment
			env = c.Environment
		}
		env.Slug = c.Plan.Slug
		env.Domain = c.Plan.Domain
		env.URLs = c.Plan.URLs
		env.AppRelativePath = c.Environment.AppRelativePath
		env.Tombstone = false
		env.Touch()
		if env.RepositoryID != "" {
			if repo := reg.Repositories[env.RepositoryID]; repo != nil && repo.PrimaryEnvironmentID == "" {
				repo.PrimaryEnvironmentID = env.ID
			}
		}
		domains := map[string]bool{c.Plan.Domain: true}
		for _, url := range c.Plan.URLs {
			domains[strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://")] = true
		}
		for domain := range domains {
			if err := reg.ReserveDomain(domain, env.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *App) composeFiles(c *Context) []string {
	files := []string{c.Plan.ComposePath}
	files = append(files, c.Config.ComposeFiles(c.Root)...)
	if overlay := tunnelOverlayPath(c); fileExists(overlay) {
		files = append(files, overlay)
	}
	return files
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (a *App) composeProfiles(c *Context) []string {
	if fileExists(tunnelOverlayPath(c)) {
		return []string{"tunnel"}
	}
	return nil
}
