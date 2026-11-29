package toolconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestComposerMountsAuthAndGitConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMPOSER_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("COMPOSER_AUTH", "")
	composerDir := filepath.Join(home, ".composer")
	if err := os.MkdirAll(composerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(composerDir, "auth.json"), []byte(`{"github-oauth":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Composer(home)
	if cfg.Env["COMPOSER_HOME"] != "/tmp/serve-composer" {
		t.Fatalf("COMPOSER_HOME = %q", cfg.Env["COMPOSER_HOME"])
	}
	if cfg.Env["GIT_CONFIG_GLOBAL"] != "/tmp/serve-gitconfig" {
		t.Fatalf("GIT_CONFIG_GLOBAL = %q", cfg.Env["GIT_CONFIG_GLOBAL"])
	}
	if !containsMount(cfg.Mounts, filepath.Join(composerDir, "auth.json"), "/tmp/serve-composer/auth.json") {
		t.Fatalf("auth.json mount missing: %+v", cfg.Mounts)
	}
	if !containsMount(cfg.Mounts, filepath.Join(home, ".gitconfig"), "/tmp/serve-gitconfig") {
		t.Fatalf("gitconfig mount missing: %+v", cfg.Mounts)
	}
}

func TestNodeMountsNpmAndYarnConfig(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{".npmrc", ".yarnrc", ".yarnrc.yml"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("registry=https://example.invalid\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Node(home)
	if cfg.Env["NPM_CONFIG_USERCONFIG"] != "/tmp/.npmrc" {
		t.Fatalf("NPM_CONFIG_USERCONFIG = %q", cfg.Env["NPM_CONFIG_USERCONFIG"])
	}
	for _, target := range []string{"/tmp/.npmrc", "/tmp/.yarnrc", "/tmp/.yarnrc.yml"} {
		if !containsMount(cfg.Mounts, filepath.Join(home, filepath.Base(target)), target) {
			t.Fatalf("mount %s missing: %+v", target, cfg.Mounts)
		}
	}
}

func TestEmptyHomeHasNoMounts(t *testing.T) {
	cfg := Node("")
	if len(cfg.Mounts) != 0 {
		t.Fatalf("unexpected mounts: %+v", cfg.Mounts)
	}
}

func containsMount(mounts []Mount, source, target string) bool {
	for _, mount := range mounts {
		if mount.Source == source && mount.Target == target && mount.ReadOnly {
			return true
		}
	}
	return false
}
