package app

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/froeschke/serve/internal/dashboard"
	"github.com/froeschke/serve/internal/state"
)

type startMember struct {
	memberID  string
	envID     string
	name      string
	workspace bool
	ctx       *Context
	err       error
}

type startSelection struct {
	group   *state.Group
	members []startMember
}

// groupStartSelection resolves the environments that must be started together.
// It returns nil for ungrouped projects and standalone workspaces.
func (a *App) groupStartSelection(ctx context.Context, c *Context) (*startSelection, error) {
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	env := c.Environment
	var group *state.Group
	var gw *state.GroupWorkspace
	primaryID := env.ID
	workspace := false
	switch {
	case env.GroupWorkspaceID != "":
		gw = reg.GroupWorkspaces[env.GroupWorkspaceID]
		if gw == nil {
			return nil, nil
		}
		group = reg.Groups[gw.GroupID]
		if group == nil {
			return nil, nil
		}
		primaryID = ""
		for memberID, workspaceID := range gw.Members {
			if workspaceID == env.ID {
				primaryID = memberID
				break
			}
		}
		if primaryID == "" || !contains(group.Members, primaryID) {
			return nil, nil
		}
		workspace = true
	case env.Primary:
		group = reg.GroupForMember(env.ID)
		if group == nil {
			return nil, nil
		}
	default:
		return nil, nil
	}

	targetName := env.Name
	if workspace {
		if primary := reg.Environments[primaryID]; primary != nil && primary.Name != "" {
			targetName = primary.Name
		}
	}
	selection := &startSelection{
		group: group,
		members: []startMember{{
			memberID:  primaryID,
			envID:     env.ID,
			name:      targetName,
			workspace: workspace,
			ctx:       c,
		}},
	}
	type peer struct {
		memberID string
		envID    string
		name     string
	}
	var peers []peer
	for _, memberID := range group.Members {
		if memberID == primaryID {
			continue
		}
		item := peer{memberID: memberID, name: memberID}
		if primary := reg.Environments[memberID]; primary != nil {
			if primary.Name != "" {
				item.name = primary.Name
			}
		}
		if workspace {
			item.envID = gw.Members[memberID]
		} else {
			item.envID = memberID
		}
		peers = append(peers, item)
	}
	sort.SliceStable(peers, func(i, j int) bool {
		if peers[i].name != peers[j].name {
			return peers[i].name < peers[j].name
		}
		return peers[i].memberID < peers[j].memberID
	})

	for _, item := range peers {
		member := startMember{
			memberID:  item.memberID,
			envID:     item.envID,
			name:      item.name,
			workspace: workspace,
		}
		if member.envID == "" {
			if workspace {
				member.err = fmt.Errorf("workspace %s has no matching worktree in project %s", groupWorkspaceName(reg, gw), item.name)
			} else {
				member.err = fmt.Errorf("group member %s is not registered", item.name)
			}
			selection.members = append(selection.members, member)
			continue
		}
		peerEnv := reg.Environments[item.envID]
		switch {
		case peerEnv == nil || peerEnv.Tombstone:
			member.err = fmt.Errorf("registered environment for project %s is missing", item.name)
		case workspace && (peerEnv.Primary || peerEnv.GroupWorkspaceID != gw.ID):
			member.err = fmt.Errorf("workspace %s is not linked to project %s in group %s", groupWorkspaceName(reg, gw), item.name, group.Name)
		case !workspace && !peerEnv.Primary:
			member.err = fmt.Errorf("group member %s does not reference a primary project", item.name)
		default:
			resolved, resolveErr := a.Resolve(ctx, ResolveOptions{Target: peerEnv.CanonicalRoot, Register: true})
			if resolveErr != nil {
				member.err = resolveErr
			} else {
				member.ctx = resolved
				member.envID = resolved.Environment.ID
				if member.name == "" || member.name == item.memberID {
					member.name = resolved.Environment.Name
				}
			}
		}
		selection.members = append(selection.members, member)
	}
	return selection, nil
}

func groupWorkspaceName(reg *state.Registry, gw *state.GroupWorkspace) string {
	if gw == nil {
		return ""
	}
	return gw.Name
}

func (a *App) upGroup(ctx context.Context, target *Context, selection *startSelection, opts UpOptions, certificate string) (*UpResult, error) {
	result, groupResult, problems := runGroupUp(ctx, target, selection, opts, func(ctx context.Context, c *Context, opts UpOptions) (*UpResult, error) {
		return a.upResolved(ctx, c, opts, certificate)
	})
	result.Certificate = certificate
	result.DashboardURL = dashboard.PublicURL
	result.Group = groupResult
	return result, errors.Join(problems...)
}

func runGroupUp(
	ctx context.Context,
	target *Context,
	selection *startSelection,
	opts UpOptions,
	run func(context.Context, *Context, UpOptions) (*UpResult, error),
) (*UpResult, *GroupUpResult, []error) {
	result := &UpResult{
		ProjectID:   target.Plan.ProjectID,
		Domain:      target.Plan.Domain,
		URLs:        target.Plan.URLs,
		Diagnostics: target.Plan.Diagnostics,
	}
	groupResult := &GroupUpResult{ID: selection.group.ID, Name: selection.group.Name}
	var problems []error
	for index, member := range selection.members {
		if err := ctx.Err(); err != nil {
			problems = append(problems, err)
			break
		}
		item := GroupUpMember{
			ProjectID: member.envID,
			Name:      member.name,
			Workspace: member.workspace,
			Status:    "failed",
		}
		if member.ctx != nil {
			item.ProjectID = member.ctx.Plan.ProjectID
			item.Domain = member.ctx.Plan.Domain
		}
		if member.err != nil {
			item.Error = member.err.Error()
			problems = append(problems, fmt.Errorf("project %s: %w", member.name, member.err))
			groupResult.Members = append(groupResult.Members, item)
			continue
		}
		memberOpts := opts
		if index > 0 {
			memberOpts.Open = false
		}
		memberResult, err := run(ctx, member.ctx, memberOpts)
		if err != nil {
			item.Error = err.Error()
			problems = append(problems, fmt.Errorf("project %s: %w", member.name, err))
			groupResult.Members = append(groupResult.Members, item)
			continue
		}
		item.Status = state.StatusRunning
		item.Domain = memberResult.Domain
		item.URL = memberResult.URLs["app"]
		groupResult.Members = append(groupResult.Members, item)
		if index == 0 {
			result = memberResult
		}
	}
	return result, groupResult, problems
}
