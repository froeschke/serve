package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/froeschke/serve/internal/compose"
	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/plan"
)

type networkTestProject struct {
	id         string
	domain     string
	dir        string
	file       string
	plan       *plan.RuntimePlan
	containers map[string]string
}

func TestSharedProxyNetworkKeepsProjectDNSIsolated(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d := docker.New(io.Discard, io.Discard)
	if err := d.Available(ctx); err != nil {
		t.Skipf("Docker is unavailable: %v", err)
	}
	image := "alpine:latest"
	if _, err := d.Output(ctx, "image", "inspect", image); err != nil {
		if _, pullErr := d.Output(ctx, "pull", "--quiet", image); pullErr != nil {
			t.Skipf("Docker image %s is unavailable: %v", image, pullErr)
		}
	}

	shared := fmt.Sprintf("serve-proxy-test-%d", time.Now().UnixNano())
	if err := d.Run(ctx, "network", "create", "--label", "dev.serve.test=true", shared); err != nil {
		t.Fatalf("create test shared network: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_ = d.Run(cleanupCtx, "network", "rm", shared)
	})

	suffix := fmt.Sprintf("%x", time.Now().UnixNano()&0xffffff)
	newProject := func(name string) *networkTestProject {
		id := "serve-netreg-" + name + "-" + suffix
		domain := name + ".localhost"
		dir := t.TempDir()
		composeFile := filepath.Join(dir, "compose.yaml")
		services := map[string]*compose.Service{}
		for _, service := range []string{"php", "web", "node"} {
			env := map[string]string{}
			if service == "node" {
				env["API_HOST"] = "web"
			}
			services[service] = &compose.Service{
				Image:       image,
				Command:     []string{"sleep", "300"},
				Environment: env,
				Networks:    map[string]*compose.NetworkAttach{"default": {}},
			}
		}
		file := &compose.File{
			Name:     id,
			Services: services,
			Networks: map[string]*compose.Network{"default": {Name: id + "_default"}},
		}
		data, err := compose.Render(file, "shared proxy DNS regression "+name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(composeFile, data, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cleanupCancel()
			_ = d.ComposeDown(cleanupCtx, dir, id, []string{composeFile})
		})
		p := &plan.RuntimePlan{
			ProjectID: id,
			Domain:    domain,
			Services: []plan.ServicePlan{
				{ID: "php", Kind: "php", Image: image, Networks: []string{"default"}},
				{ID: "web", Kind: "web", Image: image, Networks: []string{"default", plan.ProxyNetwork}, Proxy: &plan.ProxyRoute{Domain: domain, Port: 80}},
				{ID: "node", Kind: "node", Image: image, Networks: []string{"default", plan.ProxyNetwork}, Proxy: &plan.ProxyRoute{Domain: "node." + domain, Port: 3000}},
			},
		}
		if err := d.ComposeUpNoStart(ctx, dir, id, []string{composeFile}, false); err != nil {
			t.Fatalf("create project %s: %v", name, err)
		}
		created, err := d.ComposePS(ctx, dir, id, []string{composeFile}, true)
		if err != nil {
			t.Fatalf("list project %s containers: %v", name, err)
		}
		containers := map[string]string{}
		for _, container := range created {
			containers[container.Service] = container.ID
		}
		for _, service := range []string{"php", "web", "node"} {
			if containers[service] == "" {
				t.Fatalf("container %s/%s was not created", name, service)
			}
		}
		return &networkTestProject{
			id:         id,
			domain:     domain,
			dir:        dir,
			file:       composeFile,
			plan:       p,
			containers: containers,
		}
	}

	a := newProject("a")
	b := newProject("b")

	for _, p := range []*networkTestProject{a, b} {
		if err := d.NetworkConnect(ctx, shared, p.containers["php"], "php"); err != nil {
			t.Fatalf("attach stale php alias for %s: %v", p.id, err)
		}
		if err := d.NetworkConnect(ctx, shared, p.containers["web"], "web"); err != nil {
			t.Fatalf("attach legacy web alias for %s: %v", p.id, err)
		}
	}
	for _, p := range []*networkTestProject{a, b} {
		if _, err := syncServiceNetworks(ctx, d, shared, p.dir, p.id, []string{p.file}, p.plan); err != nil {
			t.Fatalf("reconcile networks for %s: %v", p.id, err)
		}
		if err := d.ComposeUp(ctx, p.dir, p.id, []string{p.file}, false); err != nil {
			t.Fatalf("start project %s: %v", p.id, err)
		}
	}

	for _, p := range []*networkTestProject{a, b} {
		networks, err := d.ContainerNetworks(ctx, p.containers["php"])
		if err != nil {
			t.Fatal(err)
		}
		if _, attached := networks[shared]; attached {
			t.Errorf("%s php must be disconnected from shared network %s", p.id, shared)
		}
		for _, service := range []string{"web", "node"} {
			networks, err := d.ContainerNetworks(ctx, p.containers[service])
			if err != nil {
				t.Fatal(err)
			}
			endpoint, ok := networks[shared]
			if !ok {
				t.Fatalf("%s %s is not attached to %s", p.id, service, shared)
			}
			wantAlias := plan.ProxyAlias(p.id, service)
			if len(endpoint.Aliases) != 1 || endpoint.Aliases[0] != wantAlias {
				t.Errorf("%s %s aliases on %s = %v, want [%s]", p.id, service, shared, endpoint.Aliases, wantAlias)
			}
		}
	}

	phpAIP := networkIP(t, d, a.containers["php"], a.id+"_default")
	phpBIP := networkIP(t, d, b.containers["php"], b.id+"_default")
	webAIP := networkIP(t, d, a.containers["web"], a.id+"_default")
	webBIP := networkIP(t, d, b.containers["web"], b.id+"_default")

	assertResolvesOnly(t, ctx, d, a.containers["web"], "getent ahostsv4 php", phpAIP, "project A web -> php")
	assertResolvesOnly(t, ctx, d, b.containers["web"], "getent ahostsv4 php", phpBIP, "project B web -> php")
	assertResolvesOnly(t, ctx, d, a.containers["node"], `getent ahostsv4 "$API_HOST"`, webAIP, "project A node -> API host web")
	assertResolvesOnly(t, ctx, d, b.containers["node"], `getent ahostsv4 "$API_HOST"`, webBIP, "project B node -> API host web")
	if webAIP == webBIP || phpAIP == phpBIP {
		t.Fatalf("test projects unexpectedly share IPs: web %s/%s php %s/%s", webAIP, webBIP, phpAIP, phpBIP)
	}
}

func networkIP(t *testing.T, d *docker.CLI, containerID, network string) string {
	t.Helper()
	networks, err := d.ContainerNetworks(context.Background(), containerID)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, ok := networks[network]
	if !ok || endpoint.IPAddress == "" {
		t.Fatalf("container %s has no IP on %s: %+v", containerID, network, networks)
	}
	return endpoint.IPAddress
}

func assertResolvesOnly(t *testing.T, ctx context.Context, d *docker.CLI, containerID, command, wantIP, label string) {
	t.Helper()
	out, err := d.Output(ctx, "exec", containerID, "sh", "-lc", command)
	if err != nil {
		t.Fatalf("%s: resolve failed: %v", label, err)
	}
	var got []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		ip := net.ParseIP(fields[0])
		if ip == nil || ip.To4() == nil || seen[fields[0]] {
			continue
		}
		seen[fields[0]] = true
		got = append(got, fields[0])
	}
	sort.Strings(got)
	if len(got) != 1 || got[0] != wantIP {
		t.Errorf("%s resolved to %v, want only %s (output: %q)", label, got, wantIP, string(out))
	}
}
