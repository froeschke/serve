package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/state"
)

func tunnelTestPlan() *plan.RuntimePlan {
	return &plan.RuntimePlan{
		ProjectID: "serve-shop-abc123",
		Domain:    "shop.localhost",
		Node:      plan.NodePlan{Enabled: true, Port: 3000},
		Services: []plan.ServicePlan{
			{ID: "php", Kind: "php"},
			{ID: "web", Kind: "web", Proxy: &plan.ProxyRoute{Domain: "shop.localhost", Port: 80}},
			{ID: "db", Kind: "database"},
			{ID: "mailpit", Kind: "mailpit", Proxy: &plan.ProxyRoute{Domain: "shop-mail.localhost", Port: 8025}},
			{ID: "node", Kind: "node", Proxy: &plan.ProxyRoute{Domain: "shop-node.localhost", Port: 3000, Websocket: true}},
		},
	}
}

func TestTunnelTargetDefaultsToPrimaryService(t *testing.T) {
	svc, port, err := tunnelTarget(tunnelTestPlan(), "")
	if err != nil {
		t.Fatal(err)
	}
	if svc.ID != "web" || port != 80 {
		t.Fatalf("target = %s:%d", svc.ID, port)
	}
}

func TestTunnelTargetUsesServiceProxyPort(t *testing.T) {
	for _, tc := range []struct {
		service string
		port    int
	}{
		{service: "web", port: 80},
		{service: "mailpit", port: 8025},
		{service: "node", port: 3000},
	} {
		svc, port, err := tunnelTarget(tunnelTestPlan(), tc.service)
		if err != nil {
			t.Fatalf("%s: %v", tc.service, err)
		}
		if svc.ID != tc.service || port != tc.port {
			t.Errorf("target = %s:%d, want %s:%d", svc.ID, port, tc.service, tc.port)
		}
	}
}

func TestTunnelTargetRejectsNonHTTPService(t *testing.T) {
	if _, _, err := tunnelTarget(tunnelTestPlan(), "db"); err == nil || !strings.Contains(err.Error(), "HTTP") {
		t.Fatalf("expected an HTTP port error, got %v", err)
	}
	if _, _, err := tunnelTarget(tunnelTestPlan(), "missing"); err == nil || !strings.Contains(err.Error(), "available") {
		t.Fatalf("expected an unknown service error, got %v", err)
	}
}

func TestRenderTunnelOverlay(t *testing.T) {
	data, err := renderTunnelOverlay(tunnelTestPlan(), "web", 80)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"cloudflare/cloudflared",
		"http://web:80",
		"profiles:",
		"tunnel",
		"dev.serve.tunnel.target: web",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("overlay is missing %q:\n%s", want, text)
		}
	}
}

func TestContainerStatusesIncludeTunnel(t *testing.T) {
	root := t.TempDir()
	composePath := filepath.Join(root, "compose.yaml")
	if err := os.WriteFile(filepath.Join(root, tunnelOverlayName), []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "docker")
	body := `#!/bin/sh
cat <<'EOF'
[{"Service":"web","State":"running","Status":"Up"},{"Service":"tunnel","State":"running","Status":"Up"}]
EOF
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{
		Paths:  state.Paths{DataDir: filepath.Join(root, "data")},
		Docker: &docker.CLI{DockerBin: script},
	}
	c := &Context{
		Environment: &state.Environment{ID: "serve-shop-abc123", ComposeProject: "serve-shop-abc123"},
		Plan: &plan.RuntimePlan{
			ComposePath: composePath,
			Services:    []plan.ServicePlan{{ID: "web", Kind: "web"}},
		},
	}
	statuses, err := a.containerStatuses(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	var tunnel *ServiceStatus
	for i := range statuses {
		if statuses[i].ID == "tunnel" {
			tunnel = &statuses[i]
		}
	}
	if tunnel == nil {
		t.Fatal("tunnel container is missing from statuses")
	}
	if !tunnel.Running || tunnel.Kind != "tunnel" {
		t.Fatalf("tunnel status = %+v", tunnel)
	}
}

func TestParseQuickTunnelURLUsesNewestHostname(t *testing.T) {
	logs := []byte(`2026-11-29T12:00:00Z INF Requesting new quick Tunnel on trycloudflare.com...
2026-11-29T12:00:01Z INF |  https://first-words.trycloudflare.com  |
2026-11-29T12:05:00Z INF |  https://second-words.trycloudflare.com  |
`)
	if got := parseQuickTunnelURL(logs); got != "https://second-words.trycloudflare.com" {
		t.Fatalf("parseQuickTunnelURL = %q", got)
	}
}

func TestParseQuickTunnelURLMissing(t *testing.T) {
	logs := []byte("2026-11-29T12:00:00Z INF Requesting new quick Tunnel on trycloudflare.com...\n")
	if got := parseQuickTunnelURL(logs); got != "" {
		t.Fatalf("parseQuickTunnelURL = %q, want empty", got)
	}
}
