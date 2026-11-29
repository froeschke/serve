package node

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectPackageManagerAndVite(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package-lock.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".nvmrc"), []byte("24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "vite.config.ts"), []byte("export default {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkg := []byte(`{"scripts":{"dev":"vite"},"devDependencies":{"vite":"^7.0.0"}}`)
	d, err := Detect(root, pkg, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if d.PackageManager != "npm" {
		t.Fatalf("package manager = %s", d.PackageManager)
	}
	if d.Version != "24" || d.VersionSource != ".nvmrc" {
		t.Fatalf("version = %s (%s)", d.Version, d.VersionSource)
	}
	if !d.HasVite || d.ViteConfig != "vite.config.ts" {
		t.Fatalf("vite detection = %+v", d)
	}
	if !d.HasScript || d.Script != "dev" {
		t.Fatalf("script detection = %+v", d)
	}
}

func TestConfiguredValuesWin(t *testing.T) {
	d, err := Detect(t.TempDir(), []byte(`{"packageManager":"pnpm@9.0.0"}`), "24", "yarn")
	if err != nil {
		t.Fatal(err)
	}
	if d.PackageManager != "yarn" || d.Version != "24" {
		t.Fatalf("detection = %+v", d)
	}
}

func TestInstallCommands(t *testing.T) {
	cases := []struct {
		pm, lock string
		want     string
	}{
		{"npm", "", "npm install"},
		{"npm", "package-lock.json", "npm ci"},
		{"pnpm", "pnpm-lock.yaml", "corepack pnpm install --frozen-lockfile"},
		{"yarn", "yarn.lock", "corepack yarn install --frozen-lockfile"},
	}
	for _, tc := range cases {
		got := InstallCommand(t.TempDir(), tc.pm, tc.lock)
		if len(got) == 0 {
			t.Fatalf("%s produced no command", tc.pm)
		}
		joined := ""
		for i, part := range got {
			if i > 0 {
				joined += " "
			}
			joined += part
		}
		if joined != tc.want {
			t.Errorf("%s/%s = %q, want %q", tc.pm, tc.lock, joined, tc.want)
		}
	}
}

func TestValidateMajor(t *testing.T) {
	if err := ValidateMajor("22.11.0"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateMajor("21"); err == nil {
		t.Fatal("expected unsupported major error")
	}
}
