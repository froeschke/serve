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

func TestDetectStandaloneDevServer(t *testing.T) {
	root := t.TempDir()
	pkg := []byte(`{"scripts":{"dev":"next dev"},"dependencies":{"next":"^16.0.0"}}`)
	d, err := Detect(root, pkg, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if d.HasVite {
		t.Fatalf("next should not be classified as Vite: %+v", d)
	}
	if d.DevServer != DevServerNode {
		t.Fatalf("dev server = %q", d.DevServer)
	}
	if d.Framework != "next" {
		t.Fatalf("framework = %q", d.Framework)
	}
	if !d.HasScript || d.Script != "dev" {
		t.Fatalf("script detection = %+v", d)
	}
}

func TestDetectPrefersFrameworkOverBundler(t *testing.T) {
	cases := map[string]string{
		`{"dependencies":{"nuxt":"^3.0.0","vite":"^6.0.0"}}`:  "nuxt",
		`{"dependencies":{"astro":"^5.0.0","vite":"^6.0.0"}}`: "astro",
		`{"devDependencies":{"@sveltejs/kit":"^2.0.0"}}`:      "sveltekit",
		`{"devDependencies":{"@remix-run/dev":"^2.0.0"}}`:     "remix",
		`{"devDependencies":{"vite":"^7.0.0"}}`:               "vite",
		`{"dependencies":{"laravel-vite-plugin":"^1.0.0"}}`:   "",
	}
	for pkg, want := range cases {
		d, err := Detect(t.TempDir(), []byte(pkg), "", "")
		if err != nil {
			t.Fatal(err)
		}
		if d.Framework != want {
			t.Errorf("Detect(%s).Framework = %q, want %q", pkg, d.Framework, want)
		}
	}
}

func TestDevServerForScript(t *testing.T) {
	cases := map[string]string{
		"vite":                       DevServerVite,
		"vite --host 0.0.0.0":        DevServerVite,
		"node_modules/.bin/vite dev": DevServerVite,
		"nuxt dev":                   DevServerNode,
		"next dev":                   DevServerNode,
		"svelte-kit dev":             DevServerNode,
		"node server.js":             DevServerNode,
		"remix vite:dev --port 3000": DevServerNode,
	}
	for script, want := range cases {
		if got := DevServerForScript(script); got != want {
			t.Errorf("DevServerForScript(%q) = %q, want %q", script, got, want)
		}
	}
}

func TestLocateNestedFrontend(t *testing.T) {
	root := t.TempDir()
	frontend := filepath.Join(root, "frontend")
	if err := os.MkdirAll(frontend, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(frontend, "package.json"), []byte(`{"scripts":{"dev":"next dev"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, err := Locate(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if dir != "frontend" {
		t.Fatalf("located directory = %q", dir)
	}
	dir, err = Locate(root, "frontend")
	if err != nil || dir != "frontend" {
		t.Fatalf("configured directory = %q, %v", dir, err)
	}
	if _, err := Locate(root, "../outside"); err == nil {
		t.Fatal("expected a path traversal error")
	}
	if _, err := Locate(root, "missing"); err == nil {
		t.Fatal("expected a missing directory error")
	}
}

func TestLocatePrefersRootDevServer(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"scripts":{"dev":"vite"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	frontend := filepath.Join(root, "frontend")
	if err := os.MkdirAll(frontend, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(frontend, "package.json"), []byte(`{"scripts":{"dev":"next dev"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, err := Locate(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if dir != "" {
		t.Fatalf("root dev server should win, located %q", dir)
	}
}

func TestDefaultDevPort(t *testing.T) {
	if got := DefaultDevPort(DevServerVite); got != 5173 {
		t.Fatalf("vite port = %d", got)
	}
	if got := DefaultDevPort(DevServerNode); got != 3000 {
		t.Fatalf("node port = %d", got)
	}
	if got := DefaultDevPort(""); got != 0 {
		t.Fatalf("default port = %d", got)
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

func TestPackageManagerVersionDoesNotSetNodeVersion(t *testing.T) {
	d, err := Detect(t.TempDir(), []byte(`{"packageManager":"pnpm@10.0.0"}`), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if d.PackageManager != "pnpm" {
		t.Fatalf("package manager = %q", d.PackageManager)
	}
	if d.Version != DefaultNodeMajor || d.VersionSource != "serve default" {
		t.Fatalf("node version = %s (%s)", d.Version, d.VersionSource)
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
