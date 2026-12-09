package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/state"
)

type poweroffTestUI struct{}

func (poweroffTestUI) Step(string, ...any)    {}
func (poweroffTestUI) Info(string, ...any)    {}
func (poweroffTestUI) Warn(string, ...any)    {}
func (poweroffTestUI) Success(string, ...any) {}
func (poweroffTestUI) Printf(string, ...any)  {}
func (poweroffTestUI) JSONEnabled() bool      { return false }
func (poweroffTestUI) EmitJSON(any) error     { return nil }

func TestPoweroffStopsEveryRegisteredEnvironment(t *testing.T) {
	root := t.TempDir()
	paths := state.Paths{
		ConfigDir: filepath.Join(root, "config"),
		DataDir:   filepath.Join(root, "data"),
		StateDir:  filepath.Join(root, "state"),
	}
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}

	bin := filepath.Join(t.TempDir(), "docker")
	logFile := filepath.Join(root, "docker.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + logFile + "\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	reg := state.NewRegistry()
	reg.Environments["primary"] = &state.Environment{
		ID: "primary", Name: "shop", Primary: true,
		Domain: "shop.localhost", ComposeProject: "primary", Status: state.StatusRunning,
	}
	reg.Environments["workspace"] = &state.Environment{
		ID: "workspace", Name: "shop-search", Primary: false,
		Domain: "shop-search.localhost", ComposeProject: "workspace", Status: state.StatusRunning,
	}
	reg.Environments["removed"] = &state.Environment{ID: "removed", Tombstone: true}
	if err := reg.Save(paths); err != nil {
		t.Fatal(err)
	}

	for id, overlay := range map[string]bool{"primary": false, "workspace": true} {
		dir := paths.ProjectDir(id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if overlay {
			if err := os.WriteFile(filepath.Join(dir, tunnelOverlayName), []byte("services: {}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	a := &App{
		Paths:  paths,
		Global: config.DefaultGlobal(),
		Docker: &docker.CLI{DockerBin: bin, Stdout: io.Discard, Stderr: io.Discard},
		UI:     poweroffTestUI{},
	}
	result, err := a.Poweroff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Projects) != 2 {
		t.Fatalf("projects = %d, want 2", len(result.Projects))
	}
	for _, project := range result.Projects {
		if !project.Stopped {
			t.Errorf("%s was not stopped: %s", project.ProjectID, project.Error)
		}
	}
	if !result.Proxy {
		t.Error("proxy was not reported as stopped")
	}

	calls, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	log := string(calls)
	for _, want := range []string{
		"info --format {{.ServerVersion}}",
		"compose --ansi never --project-directory " + paths.ProjectDir("primary") + " -p primary -f " + filepath.Join(paths.ProjectDir("primary"), "compose.yaml") + " down --remove-orphans",
		"--profile tunnel",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("docker log does not contain %q:\n%s", want, log)
		}
	}

	saved, err := state.LoadRegistry(paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"primary", "workspace"} {
		if got := saved.Environments[id].Status; got != state.StatusStopped {
			t.Errorf("%s status = %q, want stopped", id, got)
		}
	}
}
