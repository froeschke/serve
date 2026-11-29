package app

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	"github.com/froeschke/serve/internal/docker"
)

func TestDashboardReportsEmptyRegistry(t *testing.T) {
	root := t.TempDir()
	t.Setenv("SERVE_CONFIG_DIR", filepath.Join(root, "config"))
	t.Setenv("SERVE_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("SERVE_STATE_DIR", filepath.Join(root, "state"))
	a, err := New(io.Discard, io.Discard, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.Docker = &docker.CLI{DockerBin: filepath.Join(root, "missing-docker"), Stdout: io.Discard, Stderr: io.Discard}
	report, err := a.Dashboard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Projects) != 0 {
		t.Fatalf("projects = %d", len(report.Projects))
	}
	if report.DockerError == "" {
		t.Fatal("expected docker availability error")
	}
}
