package framework

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFilesDetectsNestedFrontend(t *testing.T) {
	root := t.TempDir()
	frontend := filepath.Join(root, "frontend")
	if err := os.MkdirAll(frontend, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := []byte(`{"scripts":{"dev":"next dev"},"dependencies":{"next":"^16.0.0"}}`)
	if err := os.WriteFile(filepath.Join(frontend, "package.json"), pkg, 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := LoadFiles(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if files.NodeDirectory != "frontend" {
		t.Fatalf("node directory = %q", files.NodeDirectory)
	}
	if string(files.PackageJSON) != string(pkg) {
		t.Fatalf("package.json = %s", files.PackageJSON)
	}

	files, err = LoadFiles(root, "frontend")
	if err != nil {
		t.Fatal(err)
	}
	if files.NodeDirectory != "frontend" {
		t.Fatalf("configured node directory = %q", files.NodeDirectory)
	}
}
