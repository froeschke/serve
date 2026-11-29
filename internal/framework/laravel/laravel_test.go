package laravel

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/froeschke/serve/internal/framework"
)

func TestInspectDetectsPgvector(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"artisan":       "#!/usr/bin/env php\n",
		"composer.json": `{"require":{"laravel/framework":"^12.0","php":"^8.2"}}`,
		"composer.lock": `{"packages":[{"name":"laravel/framework","version":"v12.0.0"},{"name":"pgvector/pgvector","version":"v0.2.2"}]}`,
		".env":          "DB_CONNECTION=pgsql\nDB_HOST=db\nDB_DATABASE=shop\n",
	}
	for name, contents := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := framework.LoadFiles(root, "")
	if err != nil {
		t.Fatal(err)
	}
	req, err := New().Inspect(context.Background(), root, loaded)
	if err != nil {
		t.Fatal(err)
	}
	if req.Database.Driver != "pgsql" {
		t.Fatalf("database driver = %q", req.Database.Driver)
	}
	if !req.Database.Pgvector {
		t.Fatal("expected pgvector to be detected from composer.lock")
	}
}
