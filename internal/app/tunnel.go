package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/compose"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/services"
	"github.com/froeschke/serve/internal/state"
)

const tunnelOverlayName = "tunnel.compose.yaml"

// quickTunnelPattern matches the ephemeral hostname cloudflared prints for a
// quick tunnel, for example https://random-words-1234.trycloudflare.com.
var quickTunnelPattern = regexp.MustCompile(`https://[a-z0-9][a-z0-9-]*\.trycloudflare\.com`)

type TunnelResult struct {
	URL     string `json:"url"`
	Service string `json:"service"`
	Target  string `json:"target"`
}

type TunnelStopResult struct {
	Stopped bool `json:"stopped"`
}

// StartTunnel starts a Cloudflare quick tunnel to a service in the running
// environment. With no service it targets the primary application service.
// The tunnel runs as a Compose profile service, so it survives `serve up` but
// is stopped and removed by `serve down`.
func (a *App) StartTunnel(ctx context.Context, target, service string) (*TunnelResult, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	if err := a.requireDocker(ctx); err != nil {
		return nil, err
	}
	if _, err := os.Stat(c.Plan.ComposePath); err != nil {
		return nil, fmt.Errorf("this environment has not been started; run `serve up` first")
	}
	svc, port, err := tunnelTarget(c.Plan, service)
	if err != nil {
		return nil, err
	}
	statuses, err := a.containerStatuses(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("read container status: %w", err)
	}
	if !serviceRunning(statuses, svc.ID) {
		return nil, fmt.Errorf("service %q is not running; run `serve up` first", svc.ID)
	}
	if err := a.writeTunnelOverlay(c, svc.ID, port); err != nil {
		return nil, err
	}

	a.UI.Step("Starting Cloudflare quick tunnel to %s", svc.ID)
	if err := a.Docker.ComposeUpProfile(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), "tunnel", "tunnel"); err != nil {
		return nil, fmt.Errorf("start the tunnel: %w", err)
	}
	url, err := a.waitForTunnelURL(ctx, c, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("tunnel container started but no public URL was reported: %w", err)
	}
	return &TunnelResult{
		URL:     url,
		Service: svc.ID,
		Target:  fmt.Sprintf("http://%s:%d", svc.ID, port),
	}, nil
}

// StopTunnel stops the environment's quick tunnel without stopping the rest of
// the stack. The generated overlay is kept so `serve tunnel` can start it again.
func (a *App) StopTunnel(ctx context.Context, target string) (*TunnelStopResult, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	if err := a.requireDocker(ctx); err != nil {
		return nil, err
	}
	if !fileExists(tunnelOverlayPath(c)) {
		return &TunnelStopResult{}, nil
	}
	containers, err := a.Docker.ComposePS(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), true)
	if err != nil {
		return nil, fmt.Errorf("read container status: %w", err)
	}
	running := false
	for _, container := range containers {
		if container.Service == "tunnel" && strings.EqualFold(container.State, "running") {
			running = true
			break
		}
	}
	if !running {
		return &TunnelStopResult{}, nil
	}
	if err := a.Docker.ComposeRemoveProfile(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), "tunnel", "tunnel"); err != nil {
		return nil, fmt.Errorf("stop the tunnel: %w", err)
	}
	return &TunnelStopResult{Stopped: true}, nil
}

func tunnelTarget(p *plan.RuntimePlan, requested string) (*plan.ServicePlan, int, error) {
	service := strings.TrimSpace(requested)
	if service == "" {
		for i := range p.Services {
			svc := &p.Services[i]
			if svc.Proxy != nil && svc.Proxy.Domain == p.Domain {
				if port := tunnelPort(p, svc); port > 0 {
					return svc, port, nil
				}
			}
		}
		service = "web"
	}
	svc := p.Service(service)
	if svc == nil {
		return nil, 0, fmt.Errorf("service %q is not part of this environment (available: %s)", service, strings.Join(serviceIDs(p), ", "))
	}
	port := tunnelPort(p, svc)
	if port == 0 {
		return nil, 0, fmt.Errorf("service %q does not expose an HTTP port (tunnelable: %s)", service, strings.Join(tunnelableServiceIDs(p), ", "))
	}
	return svc, port, nil
}

func tunnelPort(p *plan.RuntimePlan, svc *plan.ServicePlan) int {
	if svc.Proxy != nil && svc.Proxy.Port > 0 {
		return svc.Proxy.Port
	}
	switch svc.ID {
	case "web":
		return 80
	case "mailpit":
		return 8025
	case "floci":
		return 4566
	case "node":
		return p.Node.Port
	}
	return 0
}

func tunnelableServiceIDs(p *plan.RuntimePlan) []string {
	var out []string
	for i := range p.Services {
		if tunnelPort(p, &p.Services[i]) > 0 {
			out = append(out, p.Services[i].ID)
		}
	}
	return out
}

func tunnelOverlayPath(c *Context) string {
	return filepath.Join(filepath.Dir(c.Plan.ComposePath), tunnelOverlayName)
}

func (a *App) writeTunnelOverlay(c *Context, service string, port int) error {
	data, err := renderTunnelOverlay(c.Plan, service, port)
	if err != nil {
		return err
	}
	return state.WriteFileAtomic(tunnelOverlayPath(c), data, 0o600)
}

func renderTunnelOverlay(p *plan.RuntimePlan, service string, port int) ([]byte, error) {
	file := &compose.File{
		Services: map[string]*compose.Service{
			"tunnel": {
				Image:           services.CloudflaredImage,
				Command:         []string{"tunnel", "--no-autoupdate", "--url", fmt.Sprintf("http://%s:%d", service, port)},
				Restart:         "unless-stopped",
				StopGracePeriod: "5s",
				Networks:        map[string]*compose.NetworkAttach{"default": {}},
				Profiles:        []string{"tunnel"},
				Labels: map[string]string{
					"dev.serve.managed":       "true",
					"dev.serve.project":       p.ProjectID,
					"dev.serve.tunnel.target": service,
				},
			},
		},
	}
	return compose.Render(file, "on-demand Cloudflare quick tunnel to "+service)
}

func (a *App) readTunnelURL(ctx context.Context, c *Context) (string, error) {
	out, err := a.Docker.ComposeLogsOutput(ctx, a.Paths.ProjectDir(c.Environment.ID), c.Environment.ComposeProject, a.composeFiles(c), "500", "tunnel")
	if err != nil {
		return "", fmt.Errorf("read tunnel logs: %w", err)
	}
	if url := parseQuickTunnelURL(out); url != "" {
		return url, nil
	}
	return "", fmt.Errorf("the tunnel has not reported a public URL yet; run `serve logs tunnel`")
}

func (a *App) waitForTunnelURL(ctx context.Context, c *Context, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		url, err := a.readTunnelURL(ctx, c)
		if err == nil {
			return url, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return "", lastErr
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func serviceRunning(statuses []ServiceStatus, id string) bool {
	for _, s := range statuses {
		if s.ID == id {
			return s.Running
		}
	}
	return false
}

func parseQuickTunnelURL(logs []byte) string {
	matches := quickTunnelPattern.FindAll(logs, -1)
	if len(matches) == 0 {
		return ""
	}
	// Logs are chronological. After a restart the newest hostname is last.
	return string(matches[len(matches)-1])
}
