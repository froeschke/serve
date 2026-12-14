package node_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/froeschke/serve/internal/framework"
	nodeframework "github.com/froeschke/serve/internal/framework/node"
	"github.com/froeschke/serve/internal/plan"
)

func loadFiles(t *testing.T, root string) framework.ProjectFiles {
	t.Helper()
	files, err := framework.LoadFiles(root, "")
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const nuxtPackage = `{"scripts":{"dev":"nuxt dev"},"dependencies":{"nuxt":"^4.2.2","vue":"^3.5.26"},"packageManager":"pnpm@10.4.1"}`

func TestDetectClaimsStandaloneNodeRepository(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json", nuxtPackage)
	writeFile(t, root, "pnpm-lock.yaml", "lockfileVersion: '9.0'\n")

	ok, err := nodeframework.New().Detect(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected the node adapter to claim a Nuxt repository")
	}
}

func TestDetectSkipsLaravelRoots(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "artisan", "#!/usr/bin/env php\n")
	writeFile(t, root, "package.json", nuxtPackage)

	ok, err := nodeframework.New().Detect(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("a root with artisan belongs to the Laravel adapter")
	}
}

func TestDetectSkipsRepositoriesWithoutPackageJSON(t *testing.T) {
	ok, err := nodeframework.New().Detect(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("an empty directory is not a node project")
	}
}

func TestDetectSkipsViteScriptRoots(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json", `{"scripts":{"dev":"vite"},"devDependencies":{"vite":"^7.0.0"}}`)

	ok, err := nodeframework.New().Detect(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("a root-level vite dev script is Laravel's Vite integration, not a standalone frontend")
	}
}

func TestInspectDetectsFrameworkAndPackageManager(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json", nuxtPackage)
	writeFile(t, root, "pnpm-lock.yaml", "lockfileVersion: '9.0'\n")

	files := loadFiles(t, root)
	req, err := nodeframework.New().Inspect(context.Background(), root, files)
	if err != nil {
		t.Fatal(err)
	}
	if req.Framework != "node" {
		t.Fatalf("framework = %q", req.Framework)
	}
	if req.Node.Framework != "nuxt" || req.Node.DevServer != "node" || req.Node.PackageManager != "pnpm" {
		t.Fatalf("node detection = %+v", req.Node)
	}
	if req.Node.Directory != "" {
		t.Fatalf("directory = %q", req.Node.Directory)
	}
	if req.Database.Driver != "" || req.Redis.Used || req.Queue.Async || req.Scheduler || req.S3 {
		t.Fatal("a node project has no Laravel-side requirements")
	}
	if len(req.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", req.Diagnostics)
	}
}

func TestInspectRejectsViteScript(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json", `{"scripts":{"dev":"vite"},"devDependencies":{"vite":"^7.0.0"}}`)

	files := loadFiles(t, root)
	_, err := nodeframework.New().Inspect(context.Background(), root, files)
	if err == nil {
		t.Fatal("expected an error for a root-level vite dev script")
	}
}

func TestInspectWarnsAboutMissingLockfile(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json", nuxtPackage)

	files := loadFiles(t, root)
	req, err := nodeframework.New().Inspect(context.Background(), root, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Diagnostics) != 1 || req.Diagnostics[0].Code != "node-lockfile-missing" {
		t.Fatalf("diagnostics = %+v", req.Diagnostics)
	}
	if req.Diagnostics[0].Level != plan.LevelInfo {
		t.Fatalf("level = %q", req.Diagnostics[0].Level)
	}
}

func TestPrepareCopiesEnvExampleOnce(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".env.example", "API_URL=http://localhost:3000/api\n")
	p := &plan.RuntimePlan{Root: root}

	adapter := nodeframework.New()
	if err := adapter.Prepare(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatalf("expected .env to be created: %v", err)
	}
	if string(data) != "API_URL=http://localhost:3000/api\n" {
		t.Fatalf(".env = %q", data)
	}

	writeFile(t, root, ".env", "API_URL=https://front.localhost/api\n")
	if err := adapter.Prepare(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "API_URL=https://front.localhost/api\n" {
		t.Fatal("an existing .env must never be overwritten")
	}
}
