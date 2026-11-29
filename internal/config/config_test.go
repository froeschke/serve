package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseRejectsUnknownKeys(t *testing.T) {
	_, err := Parse([]byte("version: 1\nphp:\n  verison: 8.3\n"), "serve.yaml")
	if err == nil {
		t.Fatal("expected unknown key error")
	}
}

func TestParseToggles(t *testing.T) {
	cfg, err := Parse([]byte("version: 1\nservices:\n  redis:\n    enabled: true\n  mailpit:\n    enabled: false\n"), "serve.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Services.Redis.Enabled.Value(false) {
		t.Fatal("redis should be enabled")
	}
	if cfg.Services.Mailpit.Enabled.Value(true) {
		t.Fatal("mailpit should be disabled")
	}
}

func TestParseRejectsInvalidDomain(t *testing.T) {
	if _, err := Parse([]byte("version: 1\ndomain: example.test\n"), "serve.yaml"); err == nil {
		t.Fatal("expected domain validation error")
	}
	if _, err := Parse([]byte("version: 1\ndomain: nested.shop.localhost\n"), "serve.yaml"); err == nil {
		t.Fatal("expected nested domain validation error")
	}
}

func TestDefaultProjectIsVersioned(t *testing.T) {
	cfg := DefaultProject()
	if cfg.Version != 1 {
		t.Fatalf("version = %d", cfg.Version)
	}
	if cfg.Services.Queue.Enabled != Auto {
		t.Fatal("queue should default to auto")
	}
}

func TestParseNestedNodeDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "frontend"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "frontend", "package.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse([]byte("version: 1\nnode:\n  directory: frontend\n  dev_server: node\n  port: 4000\n"), filepath.Join(root, "serve.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Node.Directory != "frontend" || cfg.Node.DevServer != "node" || cfg.Node.Port != 4000 {
		t.Fatalf("node config = %+v", cfg.Node)
	}
}

func TestParseRejectsInvalidNodeSettings(t *testing.T) {
	root := t.TempDir()
	if _, err := Parse([]byte("version: 1\nnode:\n  dev_server: remix\n"), filepath.Join(root, "serve.yaml")); err == nil {
		t.Fatal("expected an unsupported dev server error")
	}
	if _, err := Parse([]byte("version: 1\nnode:\n  directory: ../outside\n"), filepath.Join(root, "serve.yaml")); err == nil {
		t.Fatal("expected a directory traversal error")
	}
	if _, err := Parse([]byte("version: 1\nnode:\n  port: 70000\n"), filepath.Join(root, "serve.yaml")); err == nil {
		t.Fatal("expected a port range error")
	}
}

func TestParsePgvectorToggle(t *testing.T) {
	cfg, err := Parse([]byte("version: 1\nservices:\n  database:\n    driver: postgres\n    pgvector: true\n"), "serve.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Services.Database.Pgvector.Value(false) {
		t.Fatal("pgvector should be enabled")
	}
	if _, err := Parse([]byte("version: 1\nservices:\n  database:\n    driver: mysql\n    pgvector: true\n"), "serve.yaml"); err == nil {
		t.Fatal("expected pgvector to require the postgres driver")
	}
}

func TestNormalizeDatabaseDriver(t *testing.T) {
	cases := map[string]string{
		"pgsql":      "postgres",
		"postgresql": "postgres",
		"sqlite3":    "sqlite",
		"off":        "none",
		"MariaDB":    "mariadb",
	}
	for input, want := range cases {
		if got := NormalizeDatabaseDriver(input); got != want {
			t.Errorf("NormalizeDatabaseDriver(%q) = %q, want %q", input, got, want)
		}
	}
}
