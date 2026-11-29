package doctor

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/froeschke/serve/internal/certs"
	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/docker"
	"github.com/froeschke/serve/internal/proxy"
	"github.com/froeschke/serve/internal/state"
)

type Level string

const (
	OK    Level = "ok"
	Warn  Level = "warn"
	Error Level = "error"
)

type Check struct {
	Name    string `json:"name"`
	Level   Level  `json:"level"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

type Report struct {
	Platform string  `json:"platform"`
	Checks   []Check `json:"checks"`
	Healthy  bool    `json:"healthy"`
}

func Run(ctx context.Context, paths state.Paths, global config.Global, d *docker.CLI) Report {
	r := Report{Platform: runtime.GOOS + "/" + runtime.GOARCH}
	add := func(c Check) { r.Checks = append(r.Checks, c) }

	if _, err := exec.LookPath("docker"); err != nil {
		add(Check{Name: "docker-cli", Level: Error, Message: "docker CLI is not in PATH", Fix: "install Docker Desktop or Docker Engine"})
	} else {
		add(Check{Name: "docker-cli", Level: OK, Message: "docker CLI found"})
	}

	if err := d.Available(ctx); err != nil {
		add(Check{Name: "docker-daemon", Level: Error, Message: err.Error(), Fix: "start Docker and re-run `serve doctor`"})
	} else {
		version, _ := d.Version(ctx)
		add(Check{Name: "docker-daemon", Level: OK, Message: "Docker " + version + " is reachable"})
		if compose, err := d.ComposeVersion(ctx); err != nil {
			add(Check{Name: "compose", Level: Error, Message: "Docker Compose V2 plugin is not available", Fix: "install or update Docker Compose V2"})
		} else {
			add(Check{Name: "compose", Level: OK, Message: "Compose " + compose})
		}
	}

	for _, port := range []int{global.Proxy.HTTPPort, global.Proxy.HTTPSPort} {
		if port <= 0 {
			add(Check{Name: "port", Level: Error, Message: "proxy port must be positive", Fix: "set proxy.http_port and proxy.https_port in Serve's global config"})
			continue
		}
		if err := portFree(port); err != nil {
			// A running Serve proxy legitimately owns this port.
			add(Check{Name: fmt.Sprintf("port-%d", port), Level: Warn, Message: err.Error(), Fix: "stop the process using the port or change the proxy port in Serve's global config"})
		} else {
			add(Check{Name: fmt.Sprintf("port-%d", port), Level: OK, Message: fmt.Sprintf("port %d is free", port)})
		}
	}

	if provider := global.Certs.Provider; provider == "mkcert" {
		if _, err := exec.LookPath("mkcert"); err != nil {
			add(Check{Name: "mkcert", Level: Error, Message: "certs.provider is mkcert but mkcert is not installed", Fix: "install mkcert or set certs.provider: internal"})
		} else {
			add(Check{Name: "mkcert", Level: OK, Message: "mkcert found"})
		}
	} else if _, err := exec.LookPath("mkcert"); err == nil {
		add(Check{Name: "mkcert", Level: OK, Message: "mkcert found (will be used automatically)"})
	} else {
		add(Check{Name: "mkcert", Level: OK, Message: "mkcert not found; Serve's internal CA will be used"})
	}

	certStatus, err := certs.New(paths, global).Status(ctx)
	switch {
	case err != nil:
		add(Check{Name: "certificate", Level: Warn, Message: err.Error(), Fix: "run `serve certs renew`"})
	case certStatus.CertPath == "" || !fileExists(certStatus.CertPath):
		add(Check{Name: "certificate", Level: Warn, Message: "no Serve certificate yet", Fix: "run `serve up` or `serve certs renew`"})
	case !certStatus.Trusted:
		add(Check{Name: "certificate", Level: Warn, Message: "certificate exists but is not trusted by the host", Fix: "run `serve certs trust` (may prompt for your password)"})
	default:
		add(Check{Name: "certificate", Level: OK, Message: "trusted certificate valid until " + certStatus.Expires.Format("2006-01-02")})
	}

	if ok, err := d.NetworkExists(ctx, proxy.NetworkName); err == nil && ok {
		add(Check{Name: "network", Level: OK, Message: "shared " + proxy.NetworkName + " network exists"})
	} else {
		add(Check{Name: "network", Level: Warn, Message: "shared proxy network does not exist yet", Fix: "run `serve proxy start`"})
	}

	if ok, err := d.ImageExists(ctx, global.Proxy.Image); err == nil && ok {
		add(Check{Name: "proxy-image", Level: OK, Message: "Traefik image is present locally"})
	} else {
		add(Check{Name: "proxy-image", Level: OK, Message: "Traefik image will be pulled on first start"})
	}

	for _, dir := range []string{paths.ConfigDir, paths.DataDir, paths.StateDir} {
		if err := writable(dir); err != nil {
			add(Check{Name: "storage", Level: Error, Message: err.Error(), Fix: "fix permissions or set SERVE_CONFIG_DIR/SERVE_DATA_DIR/SERVE_STATE_DIR"})
		}
	}

	r.Healthy = true
	for _, c := range r.Checks {
		if c.Level == Error {
			r.Healthy = false
		}
	}
	return r
}

func portFree(port int) error {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("port %d is in use", port)
	}
	return ln.Close()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func writable(dir string) error {
	if dir == "" {
		return fmt.Errorf("storage directory is empty")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".serve-doctor-*")
	if err != nil {
		return fmt.Errorf("%s is not writable: %w", dir, err)
	}
	name := f.Name()
	f.Close()
	_ = os.Remove(name)
	return nil
}

func (r Report) Summary() string {
	var problems []string
	for _, c := range r.Checks {
		if c.Level == Error {
			problems = append(problems, c.Name)
		}
	}
	if len(problems) == 0 {
		return "all checks passed"
	}
	return "problems: " + strings.Join(problems, ", ")
}
