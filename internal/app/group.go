package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/project"
	"github.com/froeschke/serve/internal/state"
)

type GroupMember struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
	Root      string `json:"root,omitempty"`
	Domain    string `json:"domain,omitempty"`
	Status    string `json:"status,omitempty"`
}

type GroupWorkspaceSummary struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

type Group struct {
	ID         string                  `json:"id"`
	Name       string                  `json:"name"`
	Slug       string                  `json:"slug"`
	Members    []GroupMember           `json:"members"`
	Workspaces []GroupWorkspaceSummary `json:"workspaces,omitempty"`
	CreatedAt  time.Time               `json:"createdAt"`
	UpdatedAt  time.Time               `json:"updatedAt"`
}

func (a *App) GroupCreate(ctx context.Context, name string, targets []string) (*Group, error) {
	trimmed, slug, err := groupName(name)
	if err != nil {
		return nil, err
	}
	if len(targets) < 2 {
		return nil, errors.New("a group needs at least two projects")
	}
	existingReg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	if existingReg.GroupByName(trimmed) != nil || existingReg.GroupByName(slug) != nil {
		return nil, fmt.Errorf("group %q already exists", trimmed)
	}
	members, err := a.resolveGroupTargets(ctx, targets, true)
	if err != nil {
		return nil, err
	}
	var groupID string
	err = state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		if reg.GroupByName(trimmed) != nil || reg.GroupByName(slug) != nil {
			return fmt.Errorf("group %q already exists", trimmed)
		}
		for _, member := range members {
			if existing := reg.GroupForMember(member.Environment.ID); existing != nil {
				return fmt.Errorf("project %s already belongs to group %s; remove it there first", member.Environment.Name, existing.Name)
			}
		}
		groupID = newGroupID(reg, slug)
		now := time.Now().UTC()
		ids := make([]string, 0, len(members))
		for _, member := range members {
			ids = append(ids, member.Environment.ID)
		}
		reg.Groups[groupID] = &state.Group{
			ID:        groupID,
			Name:      trimmed,
			Slug:      slug,
			Members:   ids,
			CreatedAt: now,
			UpdatedAt: now,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.GroupShow(ctx, groupID)
}

func (a *App) GroupAdd(ctx context.Context, name string, targets []string) (*Group, error) {
	if len(targets) == 0 {
		return nil, errors.New("at least one project is required")
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	group := reg.GroupByName(name)
	if group == nil {
		return nil, fmt.Errorf("group %q not found; run `serve group list`", name)
	}
	groupID := group.ID
	members, err := a.resolveGroupTargets(ctx, targets, true)
	if err != nil {
		return nil, err
	}
	err = state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		group := reg.Groups[groupID]
		if group == nil {
			return fmt.Errorf("group %q no longer exists", name)
		}
		for _, member := range members {
			if contains(group.Members, member.Environment.ID) {
				return fmt.Errorf("project %s is already in group %s", member.Environment.Name, group.Name)
			}
			if existing := reg.GroupForMember(member.Environment.ID); existing != nil {
				return fmt.Errorf("project %s already belongs to group %s; remove it there first", member.Environment.Name, existing.Name)
			}
		}
		for _, member := range members {
			group.Members = append(group.Members, member.Environment.ID)
		}
		group.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.GroupShow(ctx, groupID)
}

func (a *App) GroupRemove(ctx context.Context, name string, targets []string) (*Group, error) {
	if len(targets) == 0 {
		return nil, errors.New("at least one project is required")
	}
	members, err := a.resolveGroupTargets(ctx, targets, false)
	if err != nil {
		return nil, err
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	group := reg.GroupByName(name)
	if group == nil {
		return nil, fmt.Errorf("group %q not found; run `serve group list`", name)
	}
	groupID := group.ID
	var deleted bool
	err = state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		group := reg.Groups[groupID]
		if group == nil {
			return fmt.Errorf("group %q no longer exists", name)
		}
		for _, member := range members {
			if !contains(group.Members, member.Environment.ID) {
				return fmt.Errorf("project %s is not in group %s", member.Environment.Name, group.Name)
			}
		}
		for _, member := range members {
			reg.RemoveGroupMember(groupID, member.Environment.ID)
			detachGroupWorkspaceMember(reg, member.Environment.ID)
		}
		if reg.Groups[groupID] == nil {
			detachGroupWorkspaces(reg, groupID)
			deleted = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if deleted {
		return nil, nil
	}
	return a.GroupShow(ctx, groupID)
}

func (a *App) GroupDelete(ctx context.Context, name string) error {
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return err
	}
	group := reg.GroupByName(name)
	if group == nil {
		return fmt.Errorf("group %q not found; run `serve group list`", name)
	}
	return state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		group := reg.Groups[group.ID]
		if group == nil {
			return fmt.Errorf("group %q no longer exists", name)
		}
		detachGroupWorkspaces(reg, group.ID)
		delete(reg.Groups, group.ID)
		return nil
	})
}

func (a *App) GroupList(ctx context.Context) ([]Group, error) {
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	groups := make([]*state.Group, 0, len(reg.Groups))
	for _, group := range reg.Groups {
		groups = append(groups, group)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Name != groups[j].Name {
			return groups[i].Name < groups[j].Name
		}
		return groups[i].ID < groups[j].ID
	})
	out := make([]Group, 0, len(groups))
	for _, group := range groups {
		out = append(out, groupFromState(reg, group))
	}
	return out, nil
}

func (a *App) GroupShow(ctx context.Context, name string) (*Group, error) {
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		return nil, err
	}
	group := reg.GroupByName(name)
	if group == nil {
		return nil, fmt.Errorf("group %q not found; run `serve group list`", name)
	}
	view := groupFromState(reg, group)
	return &view, nil
}

func (a *App) resolveGroupTargets(ctx context.Context, targets []string, register bool) ([]*Context, error) {
	out := make([]*Context, 0, len(targets))
	seen := map[string]string{}
	for _, target := range targets {
		c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: register})
		if err != nil {
			return nil, err
		}
		if !c.Environment.Primary {
			return nil, fmt.Errorf("%s is a workspace; add its primary project instead", c.Canonical)
		}
		if first, ok := seen[c.Environment.ID]; ok {
			return nil, fmt.Errorf("project %s was specified more than once (%s and %s)", c.Environment.Name, first, target)
		}
		seen[c.Environment.ID] = target
		out = append(out, c)
	}
	return out, nil
}

func groupName(name string) (string, string, error) {
	trimmed := strings.TrimSpace(name)
	slug := project.Slugify(trimmed)
	if trimmed == "" || (slug == "project" && trimmed == "") {
		return "", "", errors.New("group name is required")
	}
	return trimmed, slug, nil
}

func newGroupID(reg *state.Registry, slug string) string {
	for i := 0; ; i++ {
		id := "group-" + project.Hash(fmt.Sprintf("%s-%d", slug, time.Now().UnixNano()))[:8]
		if i > 0 {
			id += fmt.Sprintf("-%d", i)
		}
		if reg.Groups[id] == nil {
			return id
		}
	}
}

func groupFromState(reg *state.Registry, group *state.Group) Group {
	view := Group{
		ID:        group.ID,
		Name:      group.Name,
		Slug:      group.Slug,
		Members:   []GroupMember{},
		CreatedAt: group.CreatedAt,
		UpdatedAt: group.UpdatedAt,
	}
	for _, id := range group.Members {
		member := GroupMember{ProjectID: id}
		if env := reg.Environments[id]; env != nil {
			member.Name = env.Name
			member.Root = env.CanonicalRoot
			member.Domain = env.Domain
			member.Status = env.Status
		}
		view.Members = append(view.Members, member)
	}
	for _, gw := range reg.GroupWorkspacesFor(group.ID) {
		summary := GroupWorkspaceSummary{ID: gw.ID, Name: gw.Name}
		for _, memberID := range group.Members {
			if envID, ok := gw.Members[memberID]; ok && envID != "" {
				if env := reg.Environments[envID]; env != nil && !env.Tombstone {
					name := memberID
					if primary := reg.Environments[memberID]; primary != nil && primary.Name != "" {
						name = primary.Name
					}
					summary.Members = append(summary.Members, name)
				}
			}
		}
		view.Workspaces = append(view.Workspaces, summary)
	}
	return view
}

func detachGroupWorkspaceMember(reg *state.Registry, primaryID string) {
	for id, gw := range reg.GroupWorkspaces {
		envID, ok := gw.Members[primaryID]
		if !ok {
			continue
		}
		if env := reg.Environments[envID]; env != nil && env.GroupWorkspaceID == gw.ID {
			env.GroupWorkspaceID = ""
			env.Touch()
		}
		delete(gw.Members, primaryID)
		gw.UpdatedAt = time.Now().UTC()
		if len(gw.Members) == 0 {
			delete(reg.GroupWorkspaces, id)
		}
	}
}

func detachGroupWorkspaces(reg *state.Registry, groupID string) {
	for id, gw := range reg.GroupWorkspaces {
		if gw.GroupID != groupID {
			continue
		}
		for _, envID := range gw.Members {
			if env := reg.Environments[envID]; env != nil && env.GroupWorkspaceID == gw.ID {
				env.GroupWorkspaceID = ""
				env.Touch()
			}
		}
		delete(reg.GroupWorkspaces, id)
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
