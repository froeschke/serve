package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froeschke/serve/internal/git"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/state"
)

func newGroupTestApp(t *testing.T) *App {
	t.Helper()
	root := t.TempDir()
	t.Setenv("SERVE_CONFIG_DIR", filepath.Join(root, "config"))
	t.Setenv("SERVE_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("SERVE_STATE_DIR", filepath.Join(root, "state"))
	a, err := New(io.Discard, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func createTestProject(t *testing.T, root string, withGit bool) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"artisan":          "#!/usr/bin/env php\n<?php\n",
		"composer.json":    `{"require":{"laravel/framework":"^11.0","php":"^8.3"}}`,
		"public/index.php": "<?php\n",
		".env.example":     "APP_NAME=Test\nDB_CONNECTION=sqlite\n",
		"serve.yaml":       "version: 1\nservices:\n  database:\n    driver: sqlite\n  redis:\n    enabled: false\n  mailpit:\n    enabled: false\n  floci:\n    enabled: false\nnode:\n  enabled: false\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !withGit {
		return root
	}
	ctx := context.Background()
	if _, err := git.Run(ctx, root, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"user.email": "test@example.com", "user.name": "Serve Test"} {
		if _, err := git.Run(ctx, root, "config", key, value); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := git.Run(ctx, root, "add", "."); err != nil {
		t.Fatal(err)
	}
	if _, err := git.Run(ctx, root, "commit", "-q", "-m", "initial"); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestGroupMembershipIsLocalAndDetachesWorkspaces(t *testing.T) {
	a := newGroupTestApp(t)
	ctx := context.Background()
	base := t.TempDir()
	api := createTestProject(t, filepath.Join(base, "api"), true)
	web := createTestProject(t, filepath.Join(base, "web"), true)

	group, err := a.GroupCreate(ctx, "ACME", []string{api, web})
	if err != nil {
		t.Fatal(err)
	}
	if group.Name != "ACME" || len(group.Members) != 2 {
		t.Fatalf("unexpected group: %+v", group)
	}
	if _, err := a.GroupCreate(ctx, "Other", []string{api}); err == nil {
		t.Fatal("expected create to require two projects")
	}
	other := createTestProject(t, filepath.Join(base, "other"), true)
	if _, err := a.GroupCreate(ctx, "Other", []string{api, other}); err == nil || !strings.Contains(err.Error(), "already belongs") {
		t.Fatalf("expected membership conflict, got %v", err)
	}

	ws, err := a.WorkspaceCreate(ctx, WorkspaceCreateOptions{Target: api, Name: "payments", NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if ws.GroupID != group.ID || len(ws.Members) != 2 {
		t.Fatalf("group workspace = %+v", ws)
	}
	for _, member := range ws.Members {
		if _, err := os.Stat(member.Path); err != nil {
			t.Fatalf("member worktree missing at %s: %v", member.Path, err)
		}
		if member.Branch != "serve/payments" {
			t.Fatalf("member branch = %q", member.Branch)
		}
	}

	updated, err := a.GroupRemove(ctx, group.ID, []string{web})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Members) != 1 {
		t.Fatalf("members after remove = %d", len(updated.Members))
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range reg.Environments {
		if env.CanonicalRoot == ws.Members[1].Path && env.GroupWorkspaceID != "" {
			t.Fatal("removed member's workspace is still linked to the group workspace")
		}
	}
	if err := a.GroupDelete(ctx, group.ID); err != nil {
		t.Fatal(err)
	}
	reg, err = state.LoadRegistry(a.Paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Groups) != 0 || len(reg.GroupWorkspaces) != 0 {
		t.Fatalf("group records remain: %+v %+v", reg.Groups, reg.GroupWorkspaces)
	}
	for _, env := range reg.Environments {
		if env.GroupWorkspaceID != "" {
			t.Fatalf("environment %s still linked to deleted group workspace %s", env.ID, env.GroupWorkspaceID)
		}
	}
}

func TestGroupWorkspaceCreationPreflightsAndRollsBack(t *testing.T) {
	a := newGroupTestApp(t)
	ctx := context.Background()
	base := t.TempDir()
	api := createTestProject(t, filepath.Join(base, "api"), true)
	web := createTestProject(t, filepath.Join(base, "web"), true)
	if _, err := a.GroupCreate(ctx, "acme", []string{api, web}); err != nil {
		t.Fatal(err)
	}

	if _, err := a.WorkspaceCreate(ctx, WorkspaceCreateOptions{Target: api, Name: "source-check", Source: web}); err == nil || !strings.Contains(err.Error(), "--source") {
		t.Fatalf("expected --source rejection, got %v", err)
	}

	// Make the second worktree fail after the first has already been created.
	if _, err := git.Run(ctx, web, "checkout", "-q", "-b", "serve/payments"); err != nil {
		t.Fatal(err)
	}
	_, err := a.WorkspaceCreate(ctx, WorkspaceCreateOptions{Target: api, Name: "payments", NoStart: true})
	if err == nil {
		t.Fatal("expected worktree creation failure")
	}
	if _, statErr := os.Stat(filepath.Join(base, "api-payments")); !os.IsNotExist(statErr) {
		t.Fatalf("first member worktree was not rolled back: %v", statErr)
	}
	if _, branchErr := git.Run(ctx, api, "rev-parse", "--verify", "refs/heads/serve/payments"); branchErr == nil {
		t.Fatal("new branch from rolled-back worktree still exists")
	}
	reg, err := state.LoadRegistry(a.Paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.GroupWorkspaces) != 0 {
		t.Fatalf("group workspace record survived rollback: %+v", reg.GroupWorkspaces)
	}
	for _, env := range reg.Environments {
		if !env.Primary && !env.Tombstone {
			t.Fatalf("workspace environment survived rollback: %s", env.CanonicalRoot)
		}
	}
}

func TestGroupWorkspaceCreationRejectsNonGitMember(t *testing.T) {
	a := newGroupTestApp(t)
	ctx := context.Background()
	base := t.TempDir()
	api := createTestProject(t, filepath.Join(base, "api"), true)
	docs := createTestProject(t, filepath.Join(base, "docs"), false)
	if _, err := a.GroupCreate(ctx, "acme", []string{api, docs}); err != nil {
		t.Fatal(err)
	}
	_, err := a.WorkspaceCreate(ctx, WorkspaceCreateOptions{Target: api, Name: "payments", NoStart: true})
	if err == nil || !strings.Contains(err.Error(), "not a Git repository") {
		t.Fatalf("expected non-git rejection, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(base, "api-payments")); !os.IsNotExist(statErr) {
		t.Fatal("worktree was created despite failed preflight")
	}
}

func TestGroupStartSelectionUsesMatchingWorkspaceAndReportsMissingPeers(t *testing.T) {
	a := newGroupTestApp(t)
	ctx := context.Background()
	base := t.TempDir()
	api := createTestProject(t, filepath.Join(base, "api"), true)
	web := createTestProject(t, filepath.Join(base, "web"), true)
	group, err := a.GroupCreate(ctx, "acme", []string{api, web})
	if err != nil {
		t.Fatal(err)
	}

	primary, err := a.Resolve(ctx, ResolveOptions{Target: api, Register: true})
	if err != nil {
		t.Fatal(err)
	}
	selection, err := a.groupStartSelection(ctx, primary)
	if err != nil {
		t.Fatal(err)
	}
	if selection == nil || len(selection.members) != 2 || !selection.members[1].ctx.Environment.Primary {
		t.Fatalf("primary selection = %+v", selection)
	}

	ws, err := a.WorkspaceCreate(ctx, WorkspaceCreateOptions{Target: api, Name: "payments", NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	workspaceEnv, err := a.Resolve(ctx, ResolveOptions{Target: ws.Path, Register: true})
	if err != nil {
		t.Fatal(err)
	}
	selection, err = a.groupStartSelection(ctx, workspaceEnv)
	if err != nil {
		t.Fatal(err)
	}
	if selection == nil || len(selection.members) != 2 {
		t.Fatalf("workspace selection = %+v", selection)
	}
	if selection.members[0].ctx.Environment.ID != workspaceEnv.Environment.ID || selection.members[0].workspace != true {
		t.Fatal("target workspace was not the first member")
	}
	if selection.members[1].workspace != true || selection.members[1].ctx.Environment.Primary {
		t.Fatal("peer selection resolved to a primary instead of its workspace")
	}
	for _, member := range selection.members {
		if member.ctx.Environment.GroupWorkspaceID == "" {
			t.Fatalf("selected environment %s is not a group workspace", member.name)
		}
	}

	if err := state.WithRegistry(ctx, a.Paths, func(reg *state.Registry) error {
		gw := reg.GroupWorkspaceByName(group.ID, "payments")
		for memberID := range gw.Members {
			if memberID == primary.Environment.ID {
				continue
			}
			delete(gw.Members, memberID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	selection, err = a.groupStartSelection(ctx, workspaceEnv)
	if err != nil {
		t.Fatal(err)
	}
	if len(selection.members) != 2 || selection.members[1].err == nil {
		t.Fatalf("missing peer was not reported: %+v", selection)
	}
}

func TestRunGroupUpAttemptsEveryMemberAndAggregatesFailures(t *testing.T) {
	target := &Context{
		Environment: &state.Environment{ID: "target"},
		Plan:        &plan.RuntimePlan{ProjectID: "target", Domain: "target.localhost", URLs: map[string]string{"app": "https://target.localhost"}},
	}
	peerA := &Context{
		Environment: &state.Environment{ID: "a"},
		Plan:        &plan.RuntimePlan{ProjectID: "a", Domain: "a.localhost", URLs: map[string]string{"app": "https://a.localhost"}},
	}
	peerB := &Context{
		Environment: &state.Environment{ID: "b"},
		Plan:        &plan.RuntimePlan{ProjectID: "b", Domain: "b.localhost", URLs: map[string]string{"app": "https://b.localhost"}},
	}
	selection := &startSelection{
		group: &state.Group{ID: "group-1", Name: "acme"},
		members: []startMember{
			{memberID: "target", envID: "target", name: "api", ctx: target},
			{memberID: "a", envID: "a", name: "broken", ctx: peerA},
			{memberID: "b", envID: "b", name: "web", ctx: peerB},
		},
	}
	var called []string
	var opens []bool
	result, groupResult, problems := runGroupUp(context.Background(), target, selection, UpOptions{Build: true, Open: true}, func(_ context.Context, c *Context, opts UpOptions) (*UpResult, error) {
		called = append(called, c.Environment.ID)
		opens = append(opens, opts.Open)
		if c.Environment.ID == "a" {
			return nil, errors.New("build failed")
		}
		return &UpResult{
			ProjectID: c.Plan.ProjectID,
			Domain:    c.Plan.Domain,
			URLs:      c.Plan.URLs,
		}, nil
	})
	if strings.Join(called, ",") != "target,a,b" {
		t.Fatalf("called = %v", called)
	}
	if len(opens) != 3 || !opens[0] || opens[1] || opens[2] {
		t.Fatalf("peer open flags = %v", opens)
	}
	if len(problems) != 1 {
		t.Fatalf("problems = %v", problems)
	}
	if groupResult == nil || len(groupResult.Members) != 3 {
		t.Fatalf("group result = %+v", groupResult)
	}
	if groupResult.Members[0].Status != state.StatusRunning || groupResult.Members[1].Status != "failed" || groupResult.Members[2].Status != state.StatusRunning {
		t.Fatalf("member statuses = %+v", groupResult.Members)
	}
	if result.ProjectID != "target" {
		t.Fatalf("target result = %+v", result)
	}
}
