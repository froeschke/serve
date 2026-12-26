package proxy

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/certs"
	"github.com/froeschke/serve/internal/compose"
	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/dashboard"
	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/state"
)

const (
	ProjectName = "serve-proxy"
	NetworkName = plan.ProxyNetwork
	ServiceName = "traefik"
)

type Manager struct {
	Paths  state.Paths
	Global config.Global
	Docker *docker.CLI
}

func New(paths state.Paths, global config.Global, d *docker.CLI) *Manager {
	return &Manager{Paths: paths, Global: global, Docker: d}
}

func (m *Manager) ComposeFile() string { return filepath.Join(m.Paths.ProxyDir(), "compose.yaml") }

func (m *Manager) Files() []string { return []string{m.ComposeFile()} }

type Status struct {
	Running   bool                    `json:"running"`
	Healthy   bool                    `json:"healthy"`
	HTTPPort  int                     `json:"httpPort"`
	HTTPSPort int                     `json:"httpsPort"`
	Cert      certs.Result            `json:"certificate"`
	Dashboard dashboard.ProcessStatus `json:"dashboard"`
}

func (m *Manager) Ensure(ctx context.Context) (certs.Result, error) {
	if err := m.Paths.Ensure(); err != nil {
		return certs.Result{}, err
	}
	cert, err := certs.New(m.Paths, m.Global).Ensure(ctx)
	if err != nil {
		return cert, err
	}
	if err := m.writeConfig(cert); err != nil {
		return cert, err
	}
	running, err := m.running(ctx)
	if err != nil {
		return cert, err
	}
	if !running {
		if err := m.start(ctx); err != nil {
			return cert, err
		}
	} else if cert.Regenerated {
		// Traefik bind-mounts a single leaf file. Recreate the container so it
		// picks up a replacement inode and the new per-project SANs.
		if err := m.Docker.Compose(ctx, m.Paths.ProxyDir(), ProjectName, m.Files(), "up", "-d", "--force-recreate", ServiceName); err != nil {
			return cert, fmt.Errorf("reload Traefik after renewing the certificate: %w", err)
		}
	}
	if err := m.ensureDashboard(); err != nil {
		return cert, err
	}
	return cert, nil
}

func (m *Manager) Start(ctx context.Context) error {
	cert, err := certs.New(m.Paths, m.Global).Ensure(ctx)
	if err != nil {
		return err
	}
	if err := m.writeConfig(cert); err != nil {
		return err
	}
	if err := m.start(ctx); err != nil {
		return err
	}
	return m.ensureDashboard()
}

func (m *Manager) start(ctx context.Context) error {
	if err := m.Docker.Compose(ctx, m.Paths.ProxyDir(), ProjectName, m.Files(), "up", "-d", "--remove-orphans"); err != nil {
		return fmt.Errorf("start global Traefik proxy: %w\nfix: check that host ports %d/%d are free and Docker is running", err, m.Global.Proxy.HTTPPort, m.Global.Proxy.HTTPSPort)
	}
	deadline := time.Now().Add(30 * time.Second)
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(m.Global.Proxy.HTTPSPort))
	for {
		conn, err := net.DialTimeout("tcp", addr, 750*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Traefik did not start listening on %s; run `serve proxy restart` and check `serve doctor`", addr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (m *Manager) Restart(ctx context.Context) error {
	cert, err := certs.New(m.Paths, m.Global).Ensure(ctx)
	if err != nil {
		return err
	}
	if err := m.writeConfig(cert); err != nil {
		return err
	}
	if err := m.Docker.Compose(ctx, m.Paths.ProxyDir(), ProjectName, m.Files(), "up", "-d", "--force-recreate", ServiceName); err != nil {
		return fmt.Errorf("restart Traefik: %w", err)
	}
	return m.ensureDashboard()
}

func (m *Manager) Stop(ctx context.Context) error {
	var composeErr error
	if _, err := os.Stat(m.ComposeFile()); err == nil {
		if err := m.Docker.Compose(ctx, m.Paths.ProxyDir(), ProjectName, m.Files(), "down", "--remove-orphans"); err != nil {
			composeErr = fmt.Errorf("stop Traefik: %w", err)
		}
	}
	pidFile, _ := m.dashboardFiles()
	dashboardErr := dashboard.StopProcess(dashboard.DefaultPort, pidFile)
	if composeErr != nil {
		return composeErr
	}
	return dashboardErr
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	st := Status{HTTPPort: m.Global.Proxy.HTTPPort, HTTPSPort: m.Global.Proxy.HTTPSPort}
	pidFile, _ := m.dashboardFiles()
	st.Dashboard = dashboard.Status(dashboard.DefaultPort, pidFile)
	cert, err := certs.New(m.Paths, m.Global).Status(ctx)
	if err == nil {
		st.Cert = cert
	}
	id, err := m.Docker.ContainerID(ctx, m.Paths.ProxyDir(), ProjectName, m.Files(), ServiceName)
	if err != nil {
		return st, nil
	}
	state, err := m.Docker.Inspect(ctx, id)
	if err != nil {
		return st, err
	}
	st.Running = state.Running
	st.Healthy = state.Health == nil || state.Health.Status == "healthy"
	return st, nil
}

func (m *Manager) dashboardFiles() (string, string) {
	dir := filepath.Join(m.Paths.StateDir, "dashboard")
	return filepath.Join(dir, "dashboard.pid"), filepath.Join(dir, "dashboard.log")
}

func (m *Manager) ensureDashboard() error {
	pidFile, logFile := m.dashboardFiles()
	return dashboard.EnsureProcess(dashboard.DefaultPort, pidFile, logFile)
}

func (m *Manager) running(ctx context.Context) (bool, error) {
	id, err := m.Docker.ContainerID(ctx, m.Paths.ProxyDir(), ProjectName, m.Files(), ServiceName)
	if err != nil {
		return false, nil
	}
	state, err := m.Docker.Inspect(ctx, id)
	if err != nil {
		return false, nil
	}
	return state.Running, nil
}

func (m *Manager) writeConfig(cert certs.Result) error {
	if err := os.MkdirAll(filepath.Join(m.Paths.ProxyDir(), "dynamic"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(m.Paths.CertsDir(), 0o700); err != nil {
		return err
	}
	tlsYAML := fmt.Sprintf(`tls:
  certificates:
    - certFile: /etc/traefik/certs/localhost.pem
      keyFile: /etc/traefik/certs/localhost-key.pem
  stores:
    default:
      defaultCertificate:
        certFile: /etc/traefik/certs/localhost.pem
        keyFile: /etc/traefik/certs/localhost-key.pem
`)
	// The fingerprint changes when the leaf certificate gains a SAN (for
	// example a new project wildcard), which makes Traefik's file provider
	// reload the renewed certificate without recreating the proxy.
	if data, err := os.ReadFile(cert.CertPath); err == nil {
		sum := sha256.Sum256(data)
		tlsYAML = fmt.Sprintf("# certificate sha256: %x\n%s", sum[:8], tlsYAML)
	}
	if err := state.WriteFileAtomic(filepath.Join(m.Paths.ProxyDir(), "dynamic", "tls.yaml"), []byte(tlsYAML), 0o600); err != nil {
		return err
	}
	dashboardYAML := fmt.Sprintf(`http:
  routers:
    serve-dashboard:
      rule: Host(%s)
      entryPoints:
        - websecure
      service: serve-dashboard
      tls: {}
  services:
    serve-dashboard:
      loadBalancer:
        servers:
          - url: http://host.docker.internal:%d
`, "`localhost`", dashboard.DefaultPort)
	if err := state.WriteFileAtomic(filepath.Join(m.Paths.ProxyDir(), "dynamic", "dashboard.yaml"), []byte(dashboardYAML), 0o600); err != nil {
		return err
	}

	httpPort := m.Global.Proxy.HTTPPort
	httpsPort := m.Global.Proxy.HTTPSPort
	image := m.Global.Proxy.Image
	if image == "" {
		image = "traefik:v3.8.0"
	}
	file := &compose.File{
		Name: ProjectName,
		Services: map[string]*compose.Service{
			ServiceName: {
				Image: image,
				Command: []string{
					"--global.checknewversion=false",
					"--global.sendanonymoususage=false",
					"--log.level=WARN",
					"--accesslog=false",
					"--api.dashboard=false",
					"--ping=true",
					"--providers.docker=true",
					"--providers.docker.exposedbydefault=false",
					"--providers.docker.network=" + NetworkName,
					"--providers.file.directory=/etc/traefik/dynamic",
					"--providers.file.watch=true",
					"--entrypoints.web.address=:80",
					"--entrypoints.web.http.redirections.entrypoint.to=websecure",
					"--entrypoints.web.http.redirections.entrypoint.scheme=https",
					"--entrypoints.websecure.address=:443",
				},
				Ports: []string{
					"127.0.0.1:" + strconv.Itoa(httpPort) + ":80",
					"127.0.0.1:" + strconv.Itoa(httpsPort) + ":443",
				},
				Volumes: []string{
					"/var/run/docker.sock:/var/run/docker.sock:ro",
					filepath.Join(m.Paths.ProxyDir(), "dynamic") + ":/etc/traefik/dynamic:ro",
					cert.CertPath + ":/etc/traefik/certs/localhost.pem:ro",
					cert.KeyPath + ":/etc/traefik/certs/localhost-key.pem:ro",
				},
				Networks: map[string]*compose.NetworkAttach{NetworkName: {}},
				ExtraHosts: []string{
					"host.docker.internal:host-gateway",
				},
				Labels: map[string]string{
					"dev.serve.managed": "true",
					"dev.serve.role":    "proxy",
				},
				Restart: "unless-stopped",
				Healthcheck: &compose.Healthcheck{
					Test:     []string{"CMD", "traefik", "healthcheck", "--ping"},
					Interval: "10s", Timeout: "3s", Retries: 5, StartPeriod: "5s",
				},
			},
		},
		Networks: map[string]*compose.Network{
			NetworkName: {Name: NetworkName},
		},
	}
	data, err := compose.Render(file, "Serve global reverse proxy. Managed automatically.")
	if err != nil {
		return err
	}
	return state.WriteFileAtomic(m.ComposeFile(), data, 0o600)
}

func (m *Manager) Network() string { return NetworkName }

func RouteURL(domain string) string { return "https://" + domain }

func ValidatePlanRoutes(p *plan.RuntimePlan) error {
	for _, svc := range p.Services {
		if svc.Proxy == nil {
			continue
		}
		if svc.Proxy.Domain == "" {
			return fmt.Errorf("service %s has an empty proxy domain", svc.ID)
		}
		if !localhostDomain(svc.Proxy.Domain) {
			return fmt.Errorf("service %s route %q is not a valid .localhost domain", svc.ID, svc.Proxy.Domain)
		}
		attached := false
		for _, n := range svc.Networks {
			if n == NetworkName {
				attached = true
			}
		}
		if !attached {
			return fmt.Errorf("service %s exposes %s but is not attached to the %s network", svc.ID, svc.Proxy.Domain, NetworkName)
		}
	}
	return nil
}

// localhostDomain accepts label.localhost and nested service routes such as
// nuxt.shop.localhost. Every label must be a valid DNS label.
func localhostDomain(domain string) bool {
	if len(domain) < len("a.localhost") || len(domain) > 253 {
		return false
	}
	if len(domain) < 10 || domain[len(domain)-10:] != ".localhost" {
		return false
	}
	prefix := domain[:len(domain)-10]
	if prefix == "" {
		return false
	}
	for _, label := range strings.Split(prefix, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}
