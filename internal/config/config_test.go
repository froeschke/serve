package config

import "testing"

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
