package services_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/froeschke/serve/internal/compose"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/services"
)

func TestRenderedComposeLeavesProxyAttachmentToServe(t *testing.T) {
	opts := testOptions(t)
	frontendDir := filepath.Join(opts.Root, "frontend")
	if err := os.MkdirAll(frontendDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"package.json":      `{"scripts":{"dev":"nuxt dev"},"dependencies":{"nuxt":"^4.2.2"},"packageManager":"npm@10.0.0"}`,
		"package-lock.json": `{}`,
	} {
		if err := os.WriteFile(filepath.Join(frontendDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts.Config.Node.Directory = "frontend"

	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasService("node") {
		t.Fatal("test plan did not include the node dev server")
	}
	data, err := compose.RenderProject(p)
	if err != nil {
		t.Fatal(err)
	}
	var rendered compose.File
	if err := yaml.Unmarshal(data, &rendered); err != nil {
		t.Fatalf("parse rendered compose: %v", err)
	}
	for _, id := range []string{"php", "web", "node"} {
		svc := rendered.Services[id]
		if svc == nil {
			t.Fatalf("missing service %s in rendered compose", id)
		}
		if _, ok := svc.Networks[plan.ProxyNetwork]; ok {
			t.Errorf("service %s must not let Compose attach it to %s with generic aliases", id, plan.ProxyNetwork)
		}
		for _, attach := range svc.Networks {
			if len(attach.Aliases) > 0 {
				t.Errorf("service %s has unexpected Compose network aliases: %v", id, attach.Aliases)
			}
		}
	}
	if got := rendered.Services["web"].Labels["traefik.docker.network"]; got != plan.ProxyNetwork {
		t.Errorf("web traefik.docker.network = %q, want %q", got, plan.ProxyNetwork)
	}
}

func TestProxyAliasIsProjectScoped(t *testing.T) {
	a := plan.ProxyAlias("serve-shop-abc123", "web")
	b := plan.ProxyAlias("serve-help-abc123", "web")
	if a == b {
		t.Fatalf("aliases collide: %q", a)
	}
	if a != "serve-shop-abc123-web" {
		t.Fatalf("alias = %q", a)
	}
	long := plan.ProxyAlias(strings.Repeat("a", 80), "scheduler")
	if len(long) > 63 || strings.HasPrefix(long, "-") || strings.HasSuffix(long, "-") {
		t.Fatalf("long alias must remain a DNS label, got %q (%d bytes)", long, len(long))
	}
}

func TestPlanKeepsProxyNetworkForRoutedServices(t *testing.T) {
	opts := testOptions(t)
	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	web := p.Service("web")
	if web == nil {
		t.Fatal("missing web service")
	}
	if !containsString(web.Networks, plan.ProxyNetwork) {
		t.Fatalf("web networks = %v, want %s", web.Networks, plan.ProxyNetwork)
	}
	php := p.Service("php")
	if php == nil {
		t.Fatal("missing php service")
	}
	if containsString(php.Networks, plan.ProxyNetwork) {
		t.Fatalf("php networks = %v, must not include %s", php.Networks, plan.ProxyNetwork)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
