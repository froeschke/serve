package project

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlug.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		s = "project"
	}
	return s
}

func Hash(canonical string) string {
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])[:8]
}

func ID(canonicalRoot string) string {
	return "serve-" + Slugify(filepath.Base(canonicalRoot)) + "-" + Hash(canonicalRoot)[:6]
}

func WorkspaceID(canonicalRoot string) string {
	return "serve-" + Slugify(filepath.Base(canonicalRoot)) + "-" + Hash(canonicalRoot)[:6]
}

func Canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve absolute path for %s: %w", path, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return filepath.Clean(abs), nil
		}
		return "", fmt.Errorf("resolve symlinks for %s: %w", path, err)
	}
	return filepath.Clean(resolved), nil
}

func Discover(start string) (string, error) {
	abs, err := filepath.Abs(start)
	if err != nil {
		return "", fmt.Errorf("resolve path %s: %w", start, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", abs, err)
	}
	if !info.IsDir() {
		abs = filepath.Dir(abs)
	}

	var composerDir string
	for dir := abs; ; dir = filepath.Dir(dir) {
		if isFile(filepath.Join(dir, "artisan")) {
			return Canonical(dir)
		}
		if composerDir == "" && isFile(filepath.Join(dir, "composer.json")) {
			composerDir = dir
		}
		if exists(filepath.Join(dir, ".git")) || isFile(filepath.Join(dir, "serve.yaml")) {
			if composerDir != "" {
				return Canonical(composerDir)
			}
			return Canonical(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	if composerDir != "" {
		return Canonical(composerDir)
	}
	return Canonical(abs)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
