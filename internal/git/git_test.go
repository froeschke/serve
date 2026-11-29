package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func initRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	runGit(t, root, "config", "user.email", "test@example.com")
	runGit(t, root, "config", "user.name", "Test")
	// macOS temp directories can be symlinks; Git records the resolved path.
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resolved, "file.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, resolved, "add", ".")
	runGit(t, resolved, "commit", "-qm", "initial")
	return resolved
}

func TestInspectAndDirty(t *testing.T) {
	ctx := context.Background()
	root := initRepo(t)
	repo, err := Inspect(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if repo.IsWorktree() {
		t.Fatal("primary checkout reported as a worktree")
	}
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tracked, untracked, err := repo.Dirty(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !tracked || len(untracked) != 1 || untracked[0] != "new.txt" {
		t.Fatalf("dirty = %t, %v", tracked, untracked)
	}
}

func TestAddAndRemoveWorktree(t *testing.T) {
	ctx := context.Background()
	root := initRepo(t)
	repo, err := Inspect(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-feature")
	if err := repo.AddWorktree(ctx, target, "serve/feature", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	wt, err := Inspect(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if !wt.IsWorktree() {
		t.Fatal("linked checkout was not reported as a worktree")
	}
	branch, err := wt.Branch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if branch != "serve/feature" {
		t.Fatalf("branch = %q", branch)
	}
	list, err := repo.Worktrees(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("worktrees = %d", len(list))
	}
	if err := repo.RemoveWorktree(ctx, target, false); err != nil {
		t.Fatal(err)
	}
}
