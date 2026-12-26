package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/git"
	"github.com/froeschke/serve/internal/project"
	"github.com/froeschke/serve/internal/services"
	"github.com/froeschke/serve/internal/state"
)

type Workspace struct {
	Name                string      `json:"name"`
	WorkspaceID         string      `json:"workspaceId,omitempty"`
	Path                string      `json:"path"`
	Branch              string      `json:"branch,omitempty"`
	BaseCommit          string      `json:"baseCommit,omitempty"`
	Domain              string      `json:"domain,omitempty"`
	URL                 string      `json:"url,omitempty"`
	Status              string      `json:"status"`
	Primary             bool        `json:"primary"`
	Ownership           string      `json:"ownership,omitempty"`
	CloneStatus         string      `json:"cloneStatus,omitempty"`
	SourceEnvironmentID string      `json:"sourceEnvironmentId,omitempty"`
	Cloned              bool        `json:"cloned"`
	GroupID             string      `json:"groupId,omitempty"`
	GroupName           string      `json:"groupName,omitempty"`
	GroupWorkspaceID    string      `json:"groupWorkspaceId,omitempty"`
	Members             []Workspace `json:"members,omitempty"`
}

type WorkspaceCreateOptions struct {
	Target  string
	Name    string
	Branch  string
	Base    string
	Path    string
	Source  string
	Detach  bool
	NoStart bool
	Empty   bool
}

func (a *App) WorkspaceCreate(ctx context.Context, opts WorkspaceCreateOptions) (*Workspace, error) {
	name := project.Slugify(opts.Name)
	if name == "" || (name == "project" && opts.Name == "") {
		return nil, errors.New("workspace name is required, for example: serve workspace create feature-billing")
	}
	parent, err := a.Resolve(ctx, ResolveOptions{Target: opts.Target, Register: true})
	if err != nil {
		return nil, err
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	if parent.Environment.Primary {
		if group := reg.GroupForMember(parent.Environment.ID); group != nil {
			return a.workspaceCreateGroup(ctx, parent, group.ID, name, opts)
		}
	}
	if parent.Repository == nil {
		return nil, fmt.Errorf("%s is not a Git repository; workspaces require Git worktrees", parent.Canonical)
	}
	repo, err := git.Inspect(ctx, parent.Canonical)
	if err != nil {
		return nil, err
	}
	if repo.IsWorktree() {
		return nil, fmt.Errorf("create workspaces from the primary checkout at %s, not from a worktree", parent.Repository.GitRoot)
	}
	if existing := workspaceByName(ctx, a.Paths, parent.Repository.ID, name); existing != nil {
		return nil, fmt.Errorf("workspace %q already exists at %s", name, existing.Root)
	}

	targetPath, err := a.workspacePath(parent, name, opts.Path)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(targetPath); err == nil {
		return nil, fmt.Errorf("target path %s already exists; choose another name or --path", targetPath)
	}
	branch := strings.TrimSpace(opts.Branch)
	if branch == "" && !opts.Detach {
		branch = "serve/" + name
	}
	base := opts.Base
	if base == "" {
		base = "HEAD"
	}
	if err := repo.AddWorktree(ctx, targetPath, branch, base, opts.Detach); err != nil {
		return nil, err
	}

	child, err := a.Resolve(ctx, ResolveOptions{Target: targetPath, Register: true})
	if err != nil {
		_ = repo.RemoveWorktree(ctx, targetPath, true)
		return nil, err
	}
	sourceID := child.Environment.SourceEnvironmentID
	if opts.Source != "" {
		source, sourceErr := a.Resolve(ctx, ResolveOptions{Target: opts.Source, Register: true})
		if sourceErr != nil {
			_ = repo.RemoveWorktree(ctx, targetPath, true)
			return nil, fmt.Errorf("resolve --source %s: %w", opts.Source, sourceErr)
		}
		sourceID = source.Environment.ID
	}
	cloneStatus := state.ClonePending
	policy := "copy"
	if opts.Empty {
		policy = "empty"
	}
	if err := state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		env := reg.Environments[child.Environment.ID]
		if env == nil {
			return fmt.Errorf("workspace %s was not registered", name)
		}
		env.Ownership = state.OwnedByServe
		env.CloneStatus = cloneStatus
		env.ClonePolicy = policy
		env.SourceEnvironmentID = sourceID
		env.BaseCommit = child.Environment.BaseCommit
		env.Touch()
		return nil
	}); err != nil {
		_ = repo.RemoveWorktree(ctx, targetPath, true)
		return nil, err
	}
	child.Environment.CloneStatus = cloneStatus
	child.Environment.ClonePolicy = policy
	child.Environment.SourceEnvironmentID = sourceID
	child.Environment.Ownership = state.OwnedByServe

	ws := workspaceFromEnvironment(child.Environment)
	if opts.NoStart {
		return &ws, nil
	}
	if _, err := a.Up(ctx, UpOptions{Target: targetPath}); err != nil {
		return &ws, fmt.Errorf("workspace %s was created but its first start failed: %w", name, err)
	}
	refreshed, err := a.WorkspaceStatus(ctx, parent.Canonical, name)
	if err != nil {
		return &ws, nil
	}
	return refreshed, nil
}

func (a *App) workspacePath(parent *Context, name, explicit string) (string, error) {
	base := strings.TrimSpace(explicit)
	if base == "" && parent.Config.Workspace.Path != "" {
		base = parent.Config.Workspace.Path
		if !filepath.IsAbs(base) {
			base = filepath.Join(parent.Canonical, base)
		}
	}
	if base == "" && a.Global.Workspace.Root != "" {
		base = a.Global.Workspace.Root
	}
	if base == "" {
		base = filepath.Dir(parent.Repository.GitRoot)
		return filepath.Join(base, filepath.Base(parent.Repository.GitRoot)+"-"+name), nil
	}
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("workspace path %q must be absolute", base)
	}
	if filepath.Base(base) == name {
		return base, nil
	}
	return filepath.Join(base, name), nil
}

func workspaceByName(ctx context.Context, paths state.Paths, repoID, name string) *state.Environment {
	reg, err := state.LoadRegistry(paths)
	if err != nil {
		return nil
	}
	return reg.WorkspaceByName(repoID, name)
}

func (a *App) WorkspaceList(ctx context.Context, target string) ([]Workspace, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	var out []Workspace
	if c.Repository != nil {
		if primary := reg.PrimaryFor(c.Repository.ID); primary != nil {
			ws := workspaceFromEnvironment(primary)
			decorateWorkspaceGroup(reg, &ws, primary)
			out = append(out, ws)
		}
		for _, env := range reg.WorkspacesFor(c.Repository.ID) {
			ws := workspaceFromEnvironment(env)
			decorateWorkspaceGroup(reg, &ws, env)
			out = append(out, ws)
		}
		return out, nil
	}
	ws := workspaceFromEnvironment(c.Environment)
	decorateWorkspaceGroup(reg, &ws, c.Environment)
	out = append(out, ws)
	return out, nil
}

func workspaceFromEnvironment(env *state.Environment) Workspace {
	return Workspace{
		Name:                env.Name,
		WorkspaceID:         env.WorkspaceID,
		Path:                env.CanonicalRoot,
		Branch:              env.Branch,
		BaseCommit:          env.BaseCommit,
		Domain:              env.Domain,
		URL:                 env.URLs["app"],
		Status:              env.Status,
		Primary:             env.Primary,
		Ownership:           env.Ownership,
		CloneStatus:         env.CloneStatus,
		SourceEnvironmentID: env.SourceEnvironmentID,
		Cloned:              env.CloneStatus == state.CloneComplete || env.CloneStatus == state.CloneSkipped,
		GroupWorkspaceID:    env.GroupWorkspaceID,
	}
}

func decorateWorkspaceGroup(reg *state.Registry, ws *Workspace, env *state.Environment) {
	if ws == nil || env == nil {
		return
	}
	gw := reg.GroupWorkspaces[env.GroupWorkspaceID]
	if gw == nil {
		return
	}
	group := reg.Groups[gw.GroupID]
	if group == nil {
		return
	}
	ws.GroupID = group.ID
	ws.GroupName = group.Name
	ws.GroupWorkspaceID = gw.ID
}

func (a *App) workspaceEnvironment(ctx context.Context, target, name string) (*state.Environment, *state.Repository, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, nil, err
	}
	if c.Repository == nil {
		return nil, nil, fmt.Errorf("%s is not part of a registered Git repository", c.Canonical)
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, nil, err
	}
	env := reg.WorkspaceByName(c.Repository.ID, project.Slugify(name))
	if env == nil {
		return nil, nil, fmt.Errorf("workspace %q not found; run `serve workspace list`", name)
	}
	return env, c.Repository, nil
}

func (a *App) WorkspaceStatus(ctx context.Context, target, name string) (*Workspace, error) {
	env, _, err := a.workspaceEnvironment(ctx, target, name)
	if err != nil {
		return nil, err
	}
	ws := workspaceFromEnvironment(env)
	if env.GroupWorkspaceID != "" {
		if grouped, groupErr := a.groupWorkspaceView(env.GroupWorkspaceID, env.ID); groupErr == nil {
			ws = *grouped
		}
	}
	if status, statusErr := a.Status(ctx, env.CanonicalRoot); statusErr == nil {
		ws.Status = status.Status
		ws.URL = status.URLs["app"]
		ws.Domain = status.Domain
	}
	return &ws, nil
}

func (a *App) WorkspacePath(ctx context.Context, target, name string) (string, error) {
	env, _, err := a.workspaceEnvironment(ctx, target, name)
	if err != nil {
		return "", err
	}
	return env.CanonicalRoot, nil
}

func (a *App) WorkspaceUp(ctx context.Context, target, name string, opts UpOptions) (*UpResult, error) {
	path, err := a.WorkspacePath(ctx, target, name)
	if err != nil {
		return nil, err
	}
	opts.Target = path
	return a.Up(ctx, opts)
}

func (a *App) WorkspaceDown(ctx context.Context, target, name string) (*Context, error) {
	path, err := a.WorkspacePath(ctx, target, name)
	if err != nil {
		return nil, err
	}
	return a.Down(ctx, DownOptions{Target: path})
}

func (a *App) WorkspaceExec(ctx context.Context, target, name, service string, command []string, tty bool) error {
	path, err := a.WorkspacePath(ctx, target, name)
	if err != nil {
		return err
	}
	return a.Exec(ctx, path, service, command, tty)
}

type WorkspaceRemoveOptions struct {
	Target         string
	Name           string
	Force          bool
	Purge          bool
	DeleteWorktree bool
	Yes            bool
}

func (a *App) WorkspaceRemove(ctx context.Context, opts WorkspaceRemoveOptions) error {
	c, err := a.Resolve(ctx, ResolveOptions{Target: opts.Target, Register: false})
	if err != nil {
		return err
	}
	if c.Repository == nil {
		return fmt.Errorf("%s is not part of a registered Git repository", c.Canonical)
	}
	target, _, err := a.workspaceEnvironment(ctx, opts.Target, opts.Name)
	if err != nil {
		return err
	}
	if target.Primary {
		return errors.New("the primary checkout cannot be removed as a workspace")
	}
	if opts.Purge && !opts.Yes {
		return errors.New("--purge deletes workspace volumes; re-run with --yes to confirm")
	}
	if opts.DeleteWorktree && target.Ownership == state.OwnedExternally && !opts.Yes {
		return fmt.Errorf("workspace %s was created outside Serve; pass --yes with --delete-worktree to delete its checkout", target.Name)
	}

	if _, statErr := os.Stat(target.CanonicalRoot); statErr == nil {
		repo, inspectErr := git.Inspect(ctx, target.CanonicalRoot)
		if inspectErr == nil && opts.DeleteWorktree {
			tracked, untracked, dirtyErr := repo.Dirty(ctx)
			if dirtyErr == nil && (tracked || len(untracked) > 0) && !opts.Force {
				detail := "uncommitted changes"
				if len(untracked) > 0 {
					detail = fmt.Sprintf("uncommitted changes and %d untracked file(s)", len(untracked))
				}
				return fmt.Errorf("worktree %s has %s; commit them or re-run with --force", target.CanonicalRoot, detail)
			}
			if ignored, ignoredErr := repo.Ignored(ctx); ignoredErr == nil && len(ignored) > 0 && !opts.Force {
				return fmt.Errorf("worktree %s has %d ignored file(s) that may contain local work; re-run with --force to proceed", target.CanonicalRoot, len(ignored))
			}
		}
		if err := a.requireDocker(ctx); err != nil {
			return err
		}
		child, resolveErr := a.Resolve(ctx, ResolveOptions{Target: target.CanonicalRoot, Register: false})
		if resolveErr == nil {
			if _, statErr := os.Stat(child.Plan.ComposePath); statErr == nil {
				_ = a.Docker.ComposeDown(ctx, a.Paths.ProjectDir(child.Plan.ProjectID), child.Plan.ProjectID, a.composeFiles(child), a.composeProfiles(child)...)
			}
		}
		if opts.DeleteWorktree {
			repo, inspectErr = git.Inspect(ctx, c.Repository.GitRoot)
			if inspectErr != nil {
				return inspectErr
			}
			if err := repo.RemoveWorktree(ctx, target.CanonicalRoot, opts.Force); err != nil {
				return fmt.Errorf("remove worktree: %w", err)
			}
		}
	}
	if opts.Purge {
		for _, suffix := range []string{"_db-data", "_redis-data", "_mailpit-data", "_floci-data"} {
			_, _ = a.Docker.Output(ctx, "volume", "rm", target.ID+suffix)
		}
	}
	return state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		env := reg.Environments[target.ID]
		if env == nil {
			return nil
		}
		if opts.Purge {
			reg.RemoveEnvironment(target.ID)
			return nil
		}
		env.Tombstone = true
		env.Status = state.StatusRemoved
		env.Touch()
		reg.ReleaseDomains(target.ID)
		return nil
	})
}

func (a *App) cloneWorkspaceData(ctx context.Context, c *Context) error {
	if c.Environment.RepositoryID == "" {
		return a.markClone(ctx, c, state.CloneSkipped)
	}
	if c.Environment.ClonePolicy == "empty" {
		if err := a.markClone(ctx, c, state.CloneRunning); err != nil {
			return err
		}
		if err := a.resetWorkspaceData(ctx, c); err != nil {
			_ = a.markClone(ctx, c, state.CloneFailed)
			return err
		}
		return a.markClone(ctx, c, state.CloneComplete)
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return err
	}
	repo := reg.Repositories[c.Environment.RepositoryID]
	if repo == nil || repo.PrimaryEnvironmentID == "" || repo.PrimaryEnvironmentID == c.Environment.ID {
		return a.markClone(ctx, c, state.CloneSkipped)
	}
	sourceID := c.Environment.SourceEnvironmentID
	if sourceID == "" {
		sourceID = repo.PrimaryEnvironmentID
	}
	source := reg.Environments[sourceID]
	if source == nil {
		return fmt.Errorf("source environment %s is not registered", sourceID)
	}
	if source.ID == c.Environment.ID {
		return fmt.Errorf("workspace %s cannot clone data from itself", c.Environment.Name)
	}
	sourceCtx, err := a.Resolve(ctx, ResolveOptions{Target: source.CanonicalRoot, Register: false})
	if err != nil {
		return fmt.Errorf("resolve clone source %s: %w", source.CanonicalRoot, err)
	}
	if sourceCtx.Plan.ProjectID != source.ID {
		return fmt.Errorf("clone source %s resolved to an unexpected environment", source.CanonicalRoot)
	}

	if err := a.markClone(ctx, c, state.CloneRunning); err != nil {
		return err
	}
	sourceWasStopped := false
	if statuses, statusErr := a.containerStatuses(ctx, sourceCtx); statusErr == nil {
		sourceWasStopped = !anyRunning(statuses)
	}
	if err := a.ensureDataServices(ctx, sourceCtx); err != nil {
		_ = a.markClone(ctx, c, state.CloneFailed)
		return fmt.Errorf("start clone source data services: %w", err)
	}
	if sourceWasStopped {
		// Do not leave a source that was stopped before cloning running.
		defer a.restoreStoppedSource(ctx, sourceCtx)
	}

	if c.Config.Workspace.CloneData.Value(true) {
		if sourceCtx.Plan.Database.Driver != c.Plan.Database.Driver {
			_ = a.markClone(ctx, c, state.CloneFailed)
			return fmt.Errorf("source uses %s but this workspace uses %s; set workspace.clone_data: false or use matching drivers", sourceCtx.Plan.Database.Driver, c.Plan.Database.Driver)
		}
		if sourceCtx.Plan.Database.Driver != "" && sourceCtx.Plan.Database.Driver != "none" {
			if sourceCtx.Plan.Database.Version != "" && c.Plan.Database.Version != "" && sourceCtx.Plan.Database.Version != c.Plan.Database.Version {
				_ = a.markClone(ctx, c, state.CloneFailed)
				return fmt.Errorf("source database version %s does not match workspace version %s; align services.database.version in serve.yaml", sourceCtx.Plan.Database.Version, c.Plan.Database.Version)
			}
			a.UI.Step("Cloning local database from %s", source.Name)
			raw, _, err := a.dumpDatabase(ctx, sourceCtx)
			if err != nil {
				_ = a.markClone(ctx, c, state.CloneFailed)
				return fmt.Errorf("dump source database: %w", err)
			}
			if err := a.restoreDatabase(ctx, c, bytes.NewReader(raw)); err != nil {
				_ = a.markClone(ctx, c, state.CloneFailed)
				return fmt.Errorf("restore workspace database: %w", err)
			}
			if err := a.resetWorkspaceTransient(ctx, c); err != nil {
				a.UI.Warn("could not clear transient queue/cache/session tables: %v", err)
			}
		}
	}

	if c.Config.Workspace.CloneUploads.Value(true) {
		if err := a.cloneUploads(sourceCtx, c); err != nil {
			_ = a.markClone(ctx, c, state.CloneFailed)
			return fmt.Errorf("clone uploaded files: %w", err)
		}
	}
	if c.Config.Workspace.CloneS3.Value(true) && sourceCtx.Plan.Floci.Enabled && c.Plan.Floci.Enabled {
		if err := a.ensureDataServices(ctx, sourceCtx); err != nil {
			_ = a.markClone(ctx, c, state.CloneFailed)
			return err
		}
		if err := a.cloneS3(ctx, sourceCtx, c); err != nil {
			_ = a.markClone(ctx, c, state.CloneFailed)
			return fmt.Errorf("clone S3 data: %w", err)
		}
	}
	return a.markClone(ctx, c, state.CloneComplete)
}

func (a *App) ensureDataServices(ctx context.Context, c *Context) error {
	var services []string
	if c.Plan.HasService("db") {
		services = append(services, "db")
	}
	if c.Plan.Floci.Enabled && c.Plan.HasService("floci") {
		services = append(services, "floci")
	}
	if len(services) == 0 {
		return nil
	}
	dir := a.Paths.ProjectDir(c.Plan.ProjectID)
	if err := a.Docker.ComposeUpServicesNoStart(ctx, dir, c.Plan.ProjectID, a.composeFiles(c), services...); err != nil {
		return err
	}
	changedRunning, err := a.syncProjectNetworks(ctx, c)
	if err != nil {
		return fmt.Errorf("configure container networks: %w", err)
	}
	if err := a.Docker.ComposeUpServices(ctx, dir, c.Plan.ProjectID, a.composeFiles(c), services...); err != nil {
		return err
	}
	if err := a.refreshProxyAfterNetworkChange(ctx, changedRunning); err != nil {
		return err
	}
	if c.Plan.HasService("db") {
		if err := a.Docker.WaitHealthy(ctx, dir, c.Plan.ProjectID, a.composeFiles(c), "db", 120*time.Second); err != nil {
			return err
		}
		if err := a.ensurePgvector(ctx, c); err != nil {
			return err
		}
	}
	if c.Plan.Floci.Enabled && c.Plan.HasService("floci-init") {
		if err := a.Docker.ComposeRun(ctx, dir, c.Plan.ProjectID, a.composeFiles(c), "floci-init", true, ""); err != nil {
			return fmt.Errorf("bootstrap local S3 bucket: %w", err)
		}
	}
	return nil
}

func (a *App) WorkspaceResume(ctx context.Context, target, name string, opts UpOptions) (*UpResult, error) {
	env, _, err := a.workspaceEnvironment(ctx, target, name)
	if err != nil {
		return nil, err
	}
	if env.CloneStatus == state.CloneComplete || env.CloneStatus == state.CloneSkipped {
		return nil, fmt.Errorf("workspace %s is already initialised; use `serve workspace up %s`", name, name)
	}
	opts.Target = env.CanonicalRoot
	return a.Up(ctx, opts)
}

type WorkspaceRefreshOptions struct {
	Target string
	Name   string
	Yes    bool
}

func (a *App) WorkspaceRefresh(ctx context.Context, opts WorkspaceRefreshOptions) error {
	if !opts.Yes {
		return errors.New("workspace refresh replaces local data; re-run with --yes to confirm")
	}
	env, _, err := a.workspaceEnvironment(ctx, opts.Target, opts.Name)
	if err != nil {
		return err
	}
	c, err := a.Resolve(ctx, ResolveOptions{Target: env.CanonicalRoot, Register: false})
	if err != nil {
		return err
	}
	if err := a.requireDocker(ctx); err != nil {
		return err
	}
	report, statusErr := a.Status(ctx, env.CanonicalRoot)
	if statusErr == nil && anyRunning(report.Services) {
		name := "pre-refresh-" + time.Now().UTC().Format("20060102T150405Z")
		if _, err := a.CreateSnapshot(ctx, env.CanonicalRoot, name); err != nil {
			return fmt.Errorf("create safety snapshot before refresh: %w", err)
		}
		if _, err := a.Down(ctx, DownOptions{Target: env.CanonicalRoot}); err != nil {
			return fmt.Errorf("stop workspace before refresh: %w", err)
		}
	}
	if err := a.resetWorkspaceData(ctx, c); err != nil {
		return err
	}
	if err := a.markClone(ctx, c, state.ClonePending); err != nil {
		return err
	}
	_, err = a.Up(ctx, UpOptions{Target: env.CanonicalRoot})
	return err
}

func (a *App) resetWorkspaceData(ctx context.Context, c *Context) error {
	if err := a.ensureDataServices(ctx, c); err != nil {
		return err
	}
	if c.Plan.Database.Driver != "" && c.Plan.Database.Driver != "none" && c.Plan.Database.Driver != "sqlite" {
		if err := a.dropDatabase(ctx, c); err != nil {
			return err
		}
		if err := a.ensurePgvector(ctx, c); err != nil {
			return err
		}
	}
	if c.Plan.Database.Driver == "sqlite" && c.Plan.Database.SQLitePath != "" {
		_ = os.Remove(filepath.Join(c.Root, filepath.FromSlash(c.Plan.Database.SQLitePath)))
	}
	rel := filepath.Join(c.Root, filepath.FromSlash(c.Environment.AppRelativePath), "storage", "app", "public")
	_ = os.RemoveAll(rel)
	if c.Plan.Floci.Enabled && c.Plan.HasService("floci") {
		if _, err := a.Docker.Output(ctx, "run", "--rm", "--network", c.Plan.ProjectID+"_default",
			"-e", "AWS_ACCESS_KEY_ID=test", "-e", "AWS_SECRET_ACCESS_KEY=test", "-e", "AWS_DEFAULT_REGION=us-east-1",
			services.AWSCLIImage, "--endpoint-url", "http://floci:4566", "s3", "rm", "s3://"+c.Plan.Floci.Bucket, "--recursive"); err != nil {
			a.UI.Warn("could not clear workspace S3 bucket: %v", err)
		}
	}
	if c.Plan.HasService("redis") {
		_, _ = a.Docker.ComposeExecOutput(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "redis", "redis-cli", "FLUSHALL")
	}
	return nil
}

func (a *App) dropDatabase(ctx context.Context, c *Context) error {
	dir := a.Paths.ProjectDir(c.Plan.ProjectID)
	var command []string
	switch c.Plan.Database.Driver {
	case "postgres":
		command = []string{"sh", "-lc", `PGPASSWORD="$POSTGRES_PASSWORD" psql -U "$POSTGRES_USER" -d postgres -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS \"$POSTGRES_DB\" WITH (FORCE)" -c "CREATE DATABASE \"$POSTGRES_DB\""`}
	case "mysql", "mariadb":
		command = []string{"sh", "-lc", "MYSQL_PWD=\"$MYSQL_PASSWORD\" mysql -u \"$MYSQL_USER\" -e \"DROP DATABASE IF EXISTS \\`$MYSQL_DATABASE\\`; CREATE DATABASE \\`$MYSQL_DATABASE\\`\""}
	default:
		return nil
	}
	return a.Docker.ComposeExec(ctx, dir, c.Plan.ProjectID, a.composeFiles(c), "db", false, command...)
}

func (a *App) resetWorkspaceTransient(ctx context.Context, c *Context) error {
	tables := []string{"sessions", "cache", "cache_locks", "jobs", "job_batches", "failed_jobs"}
	dir := a.Paths.ProjectDir(c.Plan.ProjectID)
	switch c.Plan.Database.Driver {
	case "postgres":
		var statements strings.Builder
		statements.WriteString("DO $$ BEGIN ")
		for _, table := range tables {
			fmt.Fprintf(&statements, "IF to_regclass('public.%s') IS NOT NULL THEN DELETE FROM %s; END IF; ", table, table)
		}
		statements.WriteString("END $$;")
		_, err := a.Docker.ComposeExecOutput(ctx, dir, c.Plan.ProjectID, a.composeFiles(c), "db",
			"sh", "-lc", `PGPASSWORD="$POSTGRES_PASSWORD" psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -c `+shellQuote(statements.String()))
		return err
	case "mysql", "mariadb":
		for _, table := range tables {
			_, _ = a.Docker.ComposeExecOutput(ctx, dir, c.Plan.ProjectID, a.composeFiles(c), "db",
				"sh", "-lc", `MYSQL_PWD="$MYSQL_PASSWORD" mysql -u "$MYSQL_USER" "$MYSQL_DATABASE" -e `+shellQuote("DELETE FROM `"+table+"`"))
		}
		return nil
	case "sqlite":
		path := "/app/" + filepath.ToSlash(c.Plan.Database.SQLitePath)
		var php strings.Builder
		php.WriteString(`$pdo = new PDO("sqlite:` + path + `"); `)
		for _, table := range tables {
			fmt.Fprintf(&php, `try { $pdo->exec("DELETE FROM %s"); } catch (Throwable $e) {} `, table)
		}
		user := fmt.Sprintf("%d:%d", c.Plan.UID, c.Plan.GID)
		return a.Docker.ComposeRun(ctx, dir, c.Plan.ProjectID, a.composeFiles(c), "php", true, user, "php", "-r", php.String())
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (a *App) markClone(ctx context.Context, c *Context, status string) error {
	return state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		env := reg.Environments[c.Environment.ID]
		if env == nil {
			return nil
		}
		env.CloneStatus = status
		if status == state.CloneComplete {
			now := time.Now().UTC()
			env.ClonedAt = &now
			env.CloneVersion++
			env.CloneSourceID = env.SourceEnvironmentID
		}
		env.Touch()
		return nil
	})
}

func (a *App) runPostClone(ctx context.Context, c *Context) error {
	if len(c.Config.Workspace.PostClone) == 0 {
		return nil
	}
	user := fmt.Sprintf("%d:%d", c.Plan.UID, c.Plan.GID)
	for _, command := range c.Config.Workspace.PostClone {
		a.UI.Step("Running post-clone command: %s", command)
		if err := a.Docker.ComposeRun(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "php", true, user, "sh", "-lc", command); err != nil {
			return fmt.Errorf("%s: %w", command, err)
		}
	}
	return nil
}

func (a *App) restoreStoppedSource(ctx context.Context, c *Context) {
	var services []string
	if c.Plan.HasService("db") {
		services = append(services, "db")
	}
	if c.Plan.Floci.Enabled && c.Plan.HasService("floci") {
		services = append(services, "floci")
	}
	if len(services) == 0 {
		return
	}
	if err := a.Docker.ComposeStopServices(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), services...); err != nil {
		a.UI.Warn("could not restore stopped clone source: %v", err)
	}
}

func (a *App) copySourceEnvIfAbsent(ctx context.Context, env *state.Environment) {
	if env == nil || env.Primary || env.SourceEnvironmentID == "" {
		return
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return
	}
	source := reg.Environments[env.SourceEnvironmentID]
	if source == nil {
		return
	}
	dst := filepath.Join(env.CanonicalRoot, filepath.FromSlash(env.AppRelativePath), ".env")
	if _, err := os.Stat(dst); err == nil {
		return
	}
	src := filepath.Join(source.CanonicalRoot, filepath.FromSlash(source.AppRelativePath), ".env")
	data, err := os.ReadFile(src)
	if err != nil {
		return
	}
	if err := state.WriteFileAtomic(dst, data, 0o600); err != nil {
		a.UI.Warn("could not copy local .env into workspace: %v", err)
	}
}

func (a *App) cloneUploads(primary, workspace *Context) error {
	rel := filepath.Join("storage", "app")
	src := filepath.Join(primary.Canonical, filepath.FromSlash(primary.Environment.AppRelativePath), rel)
	dst := filepath.Join(workspace.Canonical, filepath.FromSlash(workspace.Environment.AppRelativePath), rel)
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return nil
	}
	if entries, err := os.ReadDir(dst); err == nil && len(entries) > 0 {
		// Fresh worktrees contain tracked placeholders such as .gitignore.
		return copyTreeMissing(src, dst)
	}
	return copyTree(src, dst)
}

func copyTreeMissing(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if _, statErr := os.Stat(target); statErr == nil {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		info, err := d.Info()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		info, err := d.Info()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func (a *App) cloneS3(ctx context.Context, primary, workspace *Context) error {
	temp, err := os.MkdirTemp("", "serve-s3-clone-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	download := []string{
		"run", "--rm",
		"--network", primary.Plan.ProjectID + "_default",
		"-e", "AWS_ACCESS_KEY_ID=test",
		"-e", "AWS_SECRET_ACCESS_KEY=test",
		"-e", "AWS_DEFAULT_REGION=us-east-1",
		"-v", temp + ":/backup",
		services.AWSCLIImage,
		"--endpoint-url", "http://floci:4566",
		"s3", "sync", "s3://" + primary.Plan.Floci.Bucket, "/backup",
	}
	if err := a.Docker.Run(ctx, download...); err != nil {
		return fmt.Errorf("download primary bucket: %w", err)
	}
	upload := []string{
		"run", "--rm",
		"--network", workspace.Plan.ProjectID + "_default",
		"-e", "AWS_ACCESS_KEY_ID=test",
		"-e", "AWS_SECRET_ACCESS_KEY=test",
		"-e", "AWS_DEFAULT_REGION=us-east-1",
		"-v", temp + ":/backup",
		services.AWSCLIImage,
		"--endpoint-url", "http://floci:4566",
		"s3", "sync", "/backup", "s3://" + workspace.Plan.Floci.Bucket,
	}
	if err := a.Docker.Run(ctx, upload...); err != nil {
		return fmt.Errorf("upload to workspace bucket: %w", err)
	}
	return nil
}
