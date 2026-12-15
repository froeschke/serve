package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/git"
	"github.com/froeschke/serve/internal/project"
	"github.com/froeschke/serve/internal/state"
)

type groupWorktreePlan struct {
	member        *Context
	repo          *git.Repo
	path          string
	branch        string
	branchExisted bool
	branchCreated bool
}

type createdGroupWorktree struct {
	plan  groupWorktreePlan
	child *Context
	envID string
}

func (a *App) workspaceCreateGroup(ctx context.Context, target *Context, groupID, name string, opts WorkspaceCreateOptions) (*Workspace, error) {
	if opts.Source != "" {
		return nil, errors.New("--source cannot be used for a group workspace; each project clones from its own primary")
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	group := reg.Groups[groupID]
	if group == nil {
		return nil, errors.New("group no longer exists")
	}
	if reg.GroupWorkspaceByName(group.ID, name) != nil {
		return nil, fmt.Errorf("workspace %q already exists in group %s", name, group.Name)
	}

	plans := make([]groupWorktreePlan, 0, len(group.Members))
	seenPaths := map[string]string{}
	for _, memberID := range group.Members {
		memberEnv := reg.Environments[memberID]
		if memberEnv == nil || memberEnv.Tombstone || !memberEnv.Primary {
			return nil, fmt.Errorf("group %s has an unavailable member %s", group.Name, memberID)
		}
		if memberEnv.RepositoryID == "" {
			return nil, fmt.Errorf("project %s is not a Git repository; group workspaces require every member to be a Git checkout", memberEnv.Name)
		}
		if existing := reg.WorkspaceByName(memberEnv.RepositoryID, name); existing != nil {
			return nil, fmt.Errorf("project %s already has workspace %q at %s", memberEnv.Name, name, existing.Root)
		}
		member, err := a.Resolve(ctx, ResolveOptions{Target: memberEnv.CanonicalRoot, Register: true})
		if err != nil {
			return nil, fmt.Errorf("resolve group member %s: %w", memberEnv.Name, err)
		}
		if member.Repository == nil {
			return nil, fmt.Errorf("project %s is not a Git repository; group workspaces require every member to be a Git checkout", member.Environment.Name)
		}
		repo, err := git.Inspect(ctx, member.Canonical)
		if err != nil {
			return nil, err
		}
		if repo.IsWorktree() {
			return nil, fmt.Errorf("group member %s is a worktree, not a primary checkout", member.Environment.Name)
		}
		if repo.Bare {
			return nil, fmt.Errorf("group member %s is a bare Git repository", member.Environment.Name)
		}
		targetPath, err := a.groupWorkspacePath(member, name, opts.Path)
		if err != nil {
			return nil, err
		}
		if other, exists := seenPaths[targetPath]; exists {
			return nil, fmt.Errorf("projects %s and %s resolve to the same workspace path %s; choose a different --path", other, member.Environment.Name, targetPath)
		}
		seenPaths[targetPath] = member.Environment.Name
		if _, err := os.Stat(targetPath); err == nil {
			return nil, fmt.Errorf("target path %s already exists; choose another name or --path", targetPath)
		}
		branch := strings.TrimSpace(opts.Branch)
		if branch == "" && !opts.Detach {
			branch = "serve/" + name
		}
		branchExisted := false
		if branch != "" {
			branchExisted = repo.BranchExists(ctx, branch)
		}
		plans = append(plans, groupWorktreePlan{
			member:        member,
			repo:          repo,
			path:          targetPath,
			branch:        branch,
			branchExisted: branchExisted,
			branchCreated: branch != "" && !branchExisted && !opts.Detach,
		})
	}

	base := opts.Base
	if base == "" {
		base = "HEAD"
	}
	created := make([]*createdGroupWorktree, 0, len(plans))
	for _, plan := range plans {
		if err := plan.repo.AddWorktree(ctx, plan.path, plan.branch, base, opts.Detach); err != nil {
			a.rollbackGroupWorktrees(ctx, created)
			return nil, err
		}
		entry := &createdGroupWorktree{plan: plan}
		created = append(created, entry)
		child, err := a.Resolve(ctx, ResolveOptions{Target: plan.path, Register: true})
		if err != nil {
			a.rollbackGroupWorktrees(ctx, created)
			return nil, fmt.Errorf("register workspace for %s: %w", plan.member.Environment.Name, err)
		}
		entry.child = child
		entry.envID = child.Environment.ID
	}

	policy := "copy"
	if opts.Empty {
		policy = "empty"
	}
	var groupWorkspaceID string
	err = state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		group := reg.Groups[groupID]
		if group == nil {
			return errors.New("group was deleted while the workspace was being created")
		}
		if existing := reg.GroupWorkspaceByName(group.ID, name); existing != nil {
			return fmt.Errorf("workspace %q was created in group %s concurrently", name, group.Name)
		}
		for _, item := range created {
			if !contains(group.Members, item.plan.member.Environment.ID) {
				return fmt.Errorf("project %s is no longer in group %s", item.plan.member.Environment.Name, group.Name)
			}
			if env := reg.Environments[item.envID]; env == nil {
				return fmt.Errorf("workspace %s for %s was not registered", name, item.plan.member.Environment.Name)
			}
		}
		groupWorkspaceID = newGroupWorkspaceID(reg, group.ID, name)
		now := time.Now().UTC()
		gw := &state.GroupWorkspace{
			ID:        groupWorkspaceID,
			GroupID:   group.ID,
			Name:      name,
			Members:   map[string]string{},
			CreatedAt: now,
			UpdatedAt: now,
		}
		for _, item := range created {
			env := reg.Environments[item.envID]
			env.Ownership = state.OwnedByServe
			env.CloneStatus = state.ClonePending
			env.ClonePolicy = policy
			env.SourceEnvironmentID = item.plan.member.Environment.ID
			env.BaseCommit = item.child.Environment.BaseCommit
			env.GroupWorkspaceID = groupWorkspaceID
			env.Touch()
			gw.Members[item.plan.member.Environment.ID] = env.ID
		}
		reg.GroupWorkspaces[groupWorkspaceID] = gw
		return nil
	})
	if err != nil {
		a.rollbackGroupWorktrees(ctx, created)
		return nil, err
	}

	targetEnvID := ""
	for _, item := range created {
		if item.plan.member.Environment.ID == target.Environment.ID {
			targetEnvID = item.envID
			break
		}
	}
	if targetEnvID == "" {
		targetEnvID = created[0].envID
	}

	ws, err := a.groupWorkspaceView(groupWorkspaceID, targetEnvID)
	if err != nil {
		return nil, err
	}
	if opts.NoStart {
		return ws, nil
	}
	targetPath := ""
	for _, item := range created {
		if item.envID == targetEnvID {
			targetPath = item.plan.path
			break
		}
	}
	if _, err := a.Up(ctx, UpOptions{Target: targetPath}); err != nil {
		refreshed, viewErr := a.groupWorkspaceView(groupWorkspaceID, targetEnvID)
		if viewErr == nil {
			ws = refreshed
		}
		return ws, fmt.Errorf("group workspace %s was created but its first start failed: %w", name, err)
	}
	return a.groupWorkspaceView(groupWorkspaceID, targetEnvID)
}

func (a *App) groupWorkspacePath(parent *Context, name, explicit string) (string, error) {
	base := strings.TrimSpace(explicit)
	if base == "" {
		return a.workspacePath(parent, name, "")
	}
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("workspace path %q must be absolute", base)
	}
	return filepath.Join(base, filepath.Base(parent.Repository.GitRoot)+"-"+name), nil
}

func (a *App) rollbackGroupWorktrees(ctx context.Context, created []*createdGroupWorktree) {
	for i := len(created) - 1; i >= 0; i-- {
		item := created[i]
		_ = item.plan.repo.RemoveWorktree(ctx, item.plan.path, true)
		if item.plan.branchCreated {
			_, _ = git.Run(ctx, item.plan.repo.Root, "branch", "-D", item.plan.branch)
		}
	}
	ids := map[string]bool{}
	for _, item := range created {
		if item.envID != "" {
			ids[item.envID] = true
		}
	}
	if len(ids) == 0 {
		return
	}
	_ = state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		for id := range ids {
			reg.RemoveEnvironment(id)
		}
		return nil
	})
}

func newGroupWorkspaceID(reg *state.Registry, groupID, name string) string {
	for i := 0; ; i++ {
		id := "gw-" + project.Hash(fmt.Sprintf("%s-%s-%d", groupID, name, time.Now().UnixNano()))[:8]
		if i > 0 {
			id += fmt.Sprintf("-%d", i)
		}
		if reg.GroupWorkspaces[id] == nil {
			return id
		}
	}
}

func (a *App) groupWorkspaceView(groupWorkspaceID, targetEnvID string) (*Workspace, error) {
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	gw := reg.GroupWorkspaces[groupWorkspaceID]
	if gw == nil {
		return nil, fmt.Errorf("group workspace %s not found", groupWorkspaceID)
	}
	group := reg.Groups[gw.GroupID]
	if group == nil {
		return nil, fmt.Errorf("group for workspace %s not found", gw.Name)
	}
	var targetWorkspace *Workspace
	members := make([]Workspace, 0, len(gw.Members))
	for _, memberID := range group.Members {
		envID := gw.Members[memberID]
		if envID == "" {
			continue
		}
		env := reg.Environments[envID]
		if env == nil || env.Tombstone {
			continue
		}
		ws := workspaceFromEnvironment(env)
		ws.GroupID = group.ID
		ws.GroupName = group.Name
		ws.GroupWorkspaceID = gw.ID
		if env.ID == targetEnvID {
			copy := ws
			targetWorkspace = &copy
		}
		members = append(members, ws)
	}
	if targetWorkspace == nil {
		if len(members) == 0 {
			return nil, fmt.Errorf("group workspace %s has no available members", gw.Name)
		}
		copy := members[0]
		targetWorkspace = &copy
	}
	targetWorkspace.Members = members
	return targetWorkspace, nil
}
