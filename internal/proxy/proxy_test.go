package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froeschke/serve/internal/certs"
	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/state"
)

func TestLocalhostDomainAcceptsNestedServiceRoutes(t *testing.T) {
	valid := []string{"shop.localhost", "mail.shop.localhost", "nuxt.shop-billing.localhost", "localhost.localhost"}
	for _, domain := range valid {
		if !localhostDomain(domain) {
			t.Errorf("localhostDomain(%q) = false, want true", domain)
		}
	}
	invalid := []string{"", "localhost", "shop.example.com", ".shop.localhost", "shop..localhost", "-shop.localhost", "shop-.localhost", "shop.localhost."}
	for _, domain := range invalid {
		if localhostDomain(domain) {
			t.Errorf("localhostDomain(%q) = true, want false", domain)
		}
	}
}

func TestWriteConfigRoutesDashboardAndAddsHostGateway(t *testing.T) {
	root := t.TempDir()
	paths := state.Paths{
		ConfigDir: filepath.Join(root, "config"),
		DataDir:   filepath.Join(root, "data"),
		StateDir:  filepath.Join(root, "state"),
	}
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	manager := New(paths, config.DefaultGlobal(), nil)
	cert := certs.Result{
		CertPath: filepath.Join(root, "localhost.pem"),
		KeyPath:  filepath.Join(root, "localhost-key.pem"),
	}
	for _, path := range []string{cert.CertPath, cert.KeyPath} {
		if err := os.WriteFile(path, []byte("test"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := manager.writeConfig(cert); err != nil {
		t.Fatal(err)
	}
	dynamic, err := os.ReadFile(filepath.Join(paths.ProxyDir(), "dynamic", "dashboard.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"localhost", "host.docker.internal", "websecure"} {
		if !strings.Contains(string(dynamic), want) {
			t.Errorf("dashboard route is missing %q", want)
		}
	}
	composeFile, err := os.ReadFile(manager.ComposeFile())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(composeFile), "host.docker.internal:host-gateway") {
		t.Fatal("proxy compose is missing the host gateway mapping")
	}
}
