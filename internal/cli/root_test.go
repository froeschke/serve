package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := NewRootCommand(&stdout, &stderr)
	cmd.SetArgs(args)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func testHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("SERVE_CONFIG_DIR", filepath.Join(root, "config"))
	t.Setenv("SERVE_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("SERVE_STATE_DIR", filepath.Join(root, "state"))
	return root
}

func TestHelpListsCoreCommands(t *testing.T) {
	testHome(t)
	out, _, err := runCLI(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"up", "poweroff", "workspace", "config", "destroy", "setup", "ps", "dashboard", "tunnel"} {
		if !strings.Contains(out, command) {
			t.Errorf("help output is missing %q", command)
		}
	}
}

func TestTunnelHelpListsStop(t *testing.T) {
	testHome(t)
	out, _, err := runCLI(t, "tunnel", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "stop") {
		t.Fatalf("tunnel help is missing the stop command:\n%s", out)
	}
}

func TestVersionJSON(t *testing.T) {
	testHome(t)
	out, _, err := runCLI(t, "version", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]string
	if err := json.Unmarshal([]byte(out), &value); err != nil {
		t.Fatalf("version output is not JSON: %v\n%s", err, out)
	}
	if value["version"] == "" {
		t.Fatal("version is empty")
	}
}

func TestConfigValidate(t *testing.T) {
	testHome(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "serve.yaml"), []byte("version: 1\nservices:\n  redis:\n    enabled: false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := runCLI(t, "config", "validate", root, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"valid": true`) {
		t.Fatalf("unexpected output: %s", out)
	}
}

func TestConfigValidateRejectsUnknownKey(t *testing.T) {
	testHome(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "serve.yaml"), []byte("version: 1\nphp:\n  verison: 8.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLI(t, "config", "validate", root); err == nil {
		t.Fatal("expected an unknown-key error")
	}
}

func TestDestroyRequiresYes(t *testing.T) {
	testHome(t)
	root := t.TempDir()
	if _, _, err := runCLI(t, "destroy", root); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("expected a --yes error, got %v", err)
	}
}

func TestDashboardHostMustBeLoopback(t *testing.T) {
	for _, host := range []string{"localhost", "127.0.0.1", "::1"} {
		if err := validateDashboardHost(host); err != nil {
			t.Errorf("%s should be allowed: %v", host, err)
		}
	}
	for _, host := range []string{"0.0.0.0", "192.168.1.2", "example.com", ""} {
		if err := validateDashboardHost(host); err == nil {
			t.Errorf("%s should be rejected", host)
		}
	}
}
