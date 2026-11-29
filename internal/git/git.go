package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

type Repo struct {
	Root      string
	GitDir    string
	CommonDir string
	Bare      bool
}

type Worktree struct {
	Path     string
	Head     string
	Branch   string
	Bare     bool
	Detached bool
	Locked   bool
	Prunable bool
}

func Run(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(out.String()), nil
}

func Inspect(ctx context.Context, dir string) (*Repo, error) {
	root, err := Run(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s is not inside a Git repository: %w", dir, err)
	}
	gitDir, err := Run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return nil, err
	}
	commonDir, err := Run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	bareOut, _ := Run(ctx, dir, "rev-parse", "--is-bare-repository")
	return &Repo{
		Root:      root,
		GitDir:    filepath.Clean(gitDir),
		CommonDir: filepath.Clean(commonDir),
		Bare:      strings.TrimSpace(bareOut) == "true",
	}, nil
}

func (r *Repo) IsWorktree() bool {
	return filepath.Clean(r.GitDir) != filepath.Clean(r.CommonDir)
}

func (r *Repo) Head(ctx context.Context) (string, error) {
	return Run(ctx, r.Root, "rev-parse", "HEAD")
}

func (r *Repo) Branch(ctx context.Context) (string, error) {
	out, err := Run(ctx, r.Root, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {

		return "", nil
	}
	return out, nil
}

func (r *Repo) RevParse(ctx context.Context, ref string) (string, error) {
	return Run(ctx, r.Root, "rev-parse", "--verify", ref+"^{commit}")
}

func (r *Repo) BranchExists(ctx context.Context, name string) bool {
	_, err := Run(ctx, r.Root, "show-ref", "--verify", "--quiet", "refs/heads/"+name)
	return err == nil
}

func (r *Repo) BranchCheckedOutAt(ctx context.Context, branch string) (string, bool, error) {
	wts, err := r.Worktrees(ctx)
	if err != nil {
		return "", false, err
	}
	for _, wt := range wts {
		if wt.Branch == branch {
			return wt.Path, true, nil
		}
	}
	return "", false, nil
}

func (r *Repo) Worktrees(ctx context.Context) ([]Worktree, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", r.Root, "worktree", "list", "--porcelain", "-z")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git worktree list: %s", strings.TrimSpace(errb.String()))
	}
	tokens := strings.Split(out.String(), "\x00")
	var result []Worktree
	var cur *Worktree
	flush := func() {
		if cur != nil {
			result = append(result, *cur)
			cur = nil
		}
	}
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		key, value, _ := strings.Cut(tok, " ")
		switch key {
		case "worktree":
			flush()
			cur = &Worktree{Path: value}
		case "HEAD":
			if cur != nil {
				cur.Head = value
			}
		case "branch":
			if cur != nil {
				cur.Branch = strings.TrimPrefix(value, "refs/heads/")
			}
		case "bare":
			if cur != nil {
				cur.Bare = true
			}
		case "detached":
			if cur != nil {
				cur.Detached = true
			}
		case "locked":
			if cur != nil {
				cur.Locked = true
			}
		case "prunable":
			if cur != nil {
				cur.Prunable = true
			}
		}
	}
	flush()
	return result, nil
}

func (r *Repo) MainWorktreePath(ctx context.Context) (string, error) {
	wts, err := r.Worktrees(ctx)
	if err != nil {
		return "", err
	}
	if len(wts) == 0 {
		return "", errors.New("repository has no worktrees")
	}
	return wts[0].Path, nil
}

func (r *Repo) AddWorktree(ctx context.Context, path, branch, base string, detach bool) error {
	var args []string
	switch {
	case detach:
		args = []string{"worktree", "add", "--detach", path, base}
	case branch == "":
		return errors.New("branch is required unless --detach is set")
	case r.BranchExists(ctx, branch):
		args = []string{"worktree", "add", path, branch}
	default:
		args = []string{"worktree", "add", "-b", branch, path, base}
	}
	_, err := Run(ctx, r.Root, args...)
	if err != nil {
		return fmt.Errorf("create worktree at %s: %w", path, err)
	}
	return nil
}

func (r *Repo) RemoveWorktree(ctx context.Context, path string, force bool) error {
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, path)
	_, err := Run(ctx, r.Root, args...)
	return err
}

func (r *Repo) Dirty(ctx context.Context) (tracked bool, untracked []string, err error) {
	out, err := Run(ctx, r.Root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return false, nil, err
	}
	for _, entry := range strings.Split(out, "\x00") {
		if len(entry) < 3 {
			continue
		}
		if strings.HasPrefix(entry, "??") {
			untracked = append(untracked, strings.TrimSpace(entry[3:]))
		} else {
			tracked = true
		}
	}
	return tracked, untracked, nil
}

func (r *Repo) Ignored(ctx context.Context) ([]string, error) {
	out, err := Run(ctx, r.Root, "ls-files", "--others", "--ignored", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

func (r *Repo) Config(ctx context.Context, key string) (string, error) {
	return Run(ctx, r.Root, "config", "--get", key)
}

func RelativeAppPath(worktreeRoot, appRoot string) (string, error) {
	rel, err := filepath.Rel(worktreeRoot, appRoot)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("application root %s is outside worktree %s", appRoot, worktreeRoot)
	}
	if rel == "." {
		return "", nil
	}
	return rel, nil
}
