package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/state"
)

func TestCopyTreeCopiesRegularFilesAndSkipsSymlinks(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "dst")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "file.txt"), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(src, "nested", "file.txt"), filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "nested", "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Fatalf("copied data = %q", data)
	}
	if _, err := os.Lstat(filepath.Join(dst, "link")); !os.IsNotExist(err) {
		t.Fatal("symlink was copied")
	}
}

func TestCopyTreeMissingPreservesExistingFiles(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "existing.txt"), []byte("source"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "existing.txt"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyTreeMissing(src, dst); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "new.txt")); string(data) != "new" {
		t.Fatalf("new file = %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "existing.txt")); string(data) != "local" {
		t.Fatalf("existing file was overwritten with %q", data)
	}
}

func TestWorkspacePathUsesConfiguredSiblingDirectory(t *testing.T) {
	root := t.TempDir()
	appRoot := filepath.Join(root, "shop")
	if err := os.MkdirAll(appRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultProject()
	cfg.Workspace.Path = filepath.Join(root, "workspaces")
	a := &App{Global: config.DefaultGlobal()}
	parent := &Context{
		Canonical: appRoot,
		Config:    cfg,
		Repository: &state.Repository{
			GitRoot: appRoot,
		},
	}
	got, err := a.workspacePath(parent, "payments", "")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "workspaces", "payments")
	if got != want {
		t.Fatalf("workspacePath = %q, want %q", got, want)
	}
	if _, err := a.workspacePath(parent, "payments", "relative/path"); err == nil {
		t.Fatal("expected relative explicit path to be rejected")
	}
}

func TestWorkspacePathDefaultsToRepositorySibling(t *testing.T) {
	root := t.TempDir()
	gitRoot := filepath.Join(root, "shop")
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{Global: config.DefaultGlobal()}
	parent := &Context{
		Canonical:  gitRoot,
		Config:     config.DefaultProject(),
		Repository: &state.Repository{GitRoot: gitRoot},
	}
	got, err := a.workspacePath(parent, "search", "")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "shop-search")
	if got != want {
		t.Fatalf("workspacePath = %q, want %q", got, want)
	}
}
