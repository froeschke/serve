package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func createGroupCLIProject(t *testing.T, root string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"artisan":          "#!/usr/bin/env php\n<?php\n",
		"composer.json":    `{"require":{"laravel/framework":"^11.0","php":"^8.3"}}`,
		"public/index.php": "<?php\n",
		".env.example":     "APP_NAME=Test\nDB_CONNECTION=sqlite\n",
		"serve.yaml":       "version: 1\nservices:\n  database:\n    driver: sqlite\n  redis:\n    enabled: false\n  mailpit:\n    enabled: false\n  floci:\n    enabled: false\nnode:\n  enabled: false\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestGroupCommandsCreateListAndShow(t *testing.T) {
	testHome(t)
	base := t.TempDir()
	api := createGroupCLIProject(t, filepath.Join(base, "api"))
	web := createGroupCLIProject(t, filepath.Join(base, "web"))

	out, _, err := runCLI(t, "group", "create", "acme", api, web, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Members []struct {
			Name string `json:"name"`
		} `json:"members"`
	}
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("create output is not JSON: %v\n%s", err, out)
	}
	if created.ID == "" || created.Name != "acme" || len(created.Members) != 2 {
		t.Fatalf("created group = %+v", created)
	}

	out, _, err = runCLI(t, "group", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var groups []map[string]any
	if err := json.Unmarshal([]byte(out), &groups); err != nil {
		t.Fatalf("list output is not JSON: %v\n%s", err, out)
	}
	if len(groups) != 1 {
		t.Fatalf("groups = %+v", groups)
	}

	out, _, err = runCLI(t, "group", "show", "acme")
	if err != nil {
		t.Fatal(err)
	}
	if out == "" {
		t.Fatal("group show printed nothing")
	}
}
