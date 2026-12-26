package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

type CLI struct {
	DockerBin string
	Stdout    io.Writer
	Stderr    io.Writer
}

func New(stdout, stderr io.Writer) *CLI {
	return &CLI{DockerBin: "docker", Stdout: stdout, Stderr: stderr}
}

type CommandError struct {
	Args   []string
	Code   int
	Stderr string
	Err    error
}

func (e *CommandError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = e.Err.Error()
	}
	return fmt.Sprintf("%s failed (exit %d): %s", strings.Join(e.Args, " "), e.Code, msg)
}

func (e *CommandError) Unwrap() error { return e.Err }

func (c *CLI) Run(ctx context.Context, args ...string) error {
	return c.run(ctx, os.Stdin, c.Stdout, c.Stderr, args...)
}

func (c *CLI) Output(ctx context.Context, args ...string) ([]byte, error) {
	var out, errb bytes.Buffer
	if err := c.run(ctx, nil, &out, &errb, args...); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (c *CLI) Interactive(ctx context.Context, args ...string) error {
	return c.run(ctx, os.Stdin, os.Stdout, os.Stderr, args...)
}

// CombinedOutput runs a command and returns stdout and stderr together. Docker
// logs are split between the two streams, so reading only stdout can miss them.
func (c *CLI) CombinedOutput(ctx context.Context, args ...string) ([]byte, error) {
	var buf bytes.Buffer
	if err := c.run(ctx, nil, &buf, &buf, args...); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (c *CLI) run(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	bin := c.DockerBin
	if bin == "" {
		bin = "docker"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		code := -1
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
		stderrText := ""
		if buf, ok := stderr.(*bytes.Buffer); ok {
			stderrText = buf.String()
		}
		return &CommandError{Args: append([]string{bin}, args...), Code: code, Stderr: stderrText, Err: err}
	}
	return nil
}

func ComposeArgs(projectDir, project string, files []string, args ...string) []string {
	return composeArgs(projectDir, project, files, nil, args)
}

func composeArgs(projectDir, project string, files, global []string, args []string) []string {
	out := []string{"compose", "--ansi", "never"}
	out = append(out, global...)
	if projectDir != "" {
		out = append(out, "--project-directory", projectDir)
	}
	if project != "" {
		out = append(out, "-p", project)
	}
	for _, f := range files {
		out = append(out, "-f", f)
	}
	return append(out, args...)
}

func (c *CLI) Compose(ctx context.Context, projectDir, project string, files []string, args ...string) error {
	return c.Run(ctx, ComposeArgs(projectDir, project, files, args...)...)
}

func (c *CLI) ComposeOutput(ctx context.Context, projectDir, project string, files []string, args ...string) ([]byte, error) {
	return c.Output(ctx, ComposeArgs(projectDir, project, files, args...)...)
}

func (c *CLI) ComposeInteractive(ctx context.Context, projectDir, project string, files []string, args ...string) error {
	return c.Interactive(ctx, ComposeArgs(projectDir, project, files, args...)...)
}

func (c *CLI) ComposeValidate(ctx context.Context, projectDir, project string, files []string) error {
	_, err := c.ComposeOutput(ctx, projectDir, project, files, "config", "--quiet")
	return err
}

func (c *CLI) ComposeUp(ctx context.Context, projectDir, project string, files []string, build bool) error {
	args := []string{"up", "-d", "--remove-orphans"}
	if build {
		args = append(args, "--build")
	}
	return c.Compose(ctx, projectDir, project, files, args...)
}

// ComposeUpNoStart lets Serve attach shared network aliases before Traefik
// observes the container start event.
func (c *CLI) ComposeUpNoStart(ctx context.Context, projectDir, project string, files []string, build bool) error {
	args := []string{"up", "-d", "--remove-orphans", "--no-start"}
	if build {
		args = append(args, "--build")
	}
	return c.Compose(ctx, projectDir, project, files, args...)
}

func (c *CLI) ComposeUpServicesNoStart(ctx context.Context, projectDir, project string, files []string, services ...string) error {
	args := []string{"up", "-d", "--remove-orphans", "--no-start"}
	args = append(args, services...)
	return c.Compose(ctx, projectDir, project, files, args...)
}

func (c *CLI) ComposeDown(ctx context.Context, projectDir, project string, files []string, profiles ...string) error {
	return c.Run(ctx, composeArgs(projectDir, project, files, profileFlags(profiles), []string{"down", "--remove-orphans"})...)
}

func (c *CLI) ComposeDownVolumes(ctx context.Context, projectDir, project string, files []string, profiles ...string) error {
	return c.Run(ctx, composeArgs(projectDir, project, files, profileFlags(profiles), []string{"down", "--volumes", "--remove-orphans"})...)
}

func profileFlags(profiles []string) []string {
	var out []string
	for _, profile := range profiles {
		if profile != "" {
			out = append(out, "--profile", profile)
		}
	}
	return out
}

func (c *CLI) ComposeUpServices(ctx context.Context, projectDir, project string, files []string, services ...string) error {
	args := []string{"up", "-d", "--remove-orphans"}
	args = append(args, services...)
	return c.Compose(ctx, projectDir, project, files, args...)
}

// ComposeUpProfile starts a service that belongs to an inactive Compose
// profile. It does not start dependencies, so callers can keep an on-demand
// helper container independent of the existing stack.
func (c *CLI) ComposeUpProfile(ctx context.Context, projectDir, project string, files []string, profile string, services ...string) error {
	args := []string{"up", "-d", "--no-deps"}
	args = append(args, services...)
	return c.Run(ctx, composeArgs(projectDir, project, files, []string{"--profile", profile}, args)...)
}

func (c *CLI) ComposeStopServices(ctx context.Context, projectDir, project string, files []string, services ...string) error {
	args := append([]string{"stop"}, services...)
	return c.Compose(ctx, projectDir, project, files, args...)
}

func (c *CLI) ComposeRemoveProfile(ctx context.Context, projectDir, project string, files []string, profile string, services ...string) error {
	args := append([]string{"rm", "--stop", "--force"}, services...)
	return c.Run(ctx, composeArgs(projectDir, project, files, profileFlags([]string{profile}), args)...)
}

func (c *CLI) ComposeRestart(ctx context.Context, projectDir, project string, files []string, services ...string) error {
	args := append([]string{"restart"}, services...)
	return c.Compose(ctx, projectDir, project, files, args...)
}

func (c *CLI) Available(ctx context.Context) error {
	if _, err := exec.LookPath(c.bin()); err != nil {
		return fmt.Errorf("docker CLI not found in PATH: install Docker Desktop or Docker Engine")
	}
	if _, err := c.Output(ctx, "info", "--format", "{{.ServerVersion}}"); err != nil {
		return fmt.Errorf("Docker daemon is not reachable: %w", err)
	}
	return nil
}

func (c *CLI) Version(ctx context.Context) (string, error) {
	out, err := c.Output(ctx, "version", "--format", "{{.Server.Version}}")
	return strings.TrimSpace(string(out)), err
}

func (c *CLI) ComposeVersion(ctx context.Context) (string, error) {
	out, err := c.Output(ctx, "compose", "version", "--short")
	return strings.TrimSpace(string(out)), err
}

func (c *CLI) bin() string {
	if c.DockerBin != "" {
		return c.DockerBin
	}
	return "docker"
}

func (c *CLI) ContainerID(ctx context.Context, projectDir, project string, files []string, service string) (string, error) {
	out, err := c.ComposeOutput(ctx, projectDir, project, files, "ps", "-q", service)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", fmt.Errorf("service %s is not running", service)
	}
	return strings.Split(id, "\n")[0], nil
}

type State struct {
	Status   string `json:"Status"`
	Running  bool   `json:"Running"`
	ExitCode int    `json:"ExitCode"`
	Health   *struct {
		Status string `json:"Status"`
	} `json:"Health"`
}

type ContainerNetwork struct {
	Aliases   []string `json:"Aliases"`
	IPAddress string   `json:"IPAddress"`
}

func (c *CLI) Inspect(ctx context.Context, container string) (State, error) {
	out, err := c.Output(ctx, "inspect", "--format", "{{json .State}}", container)
	if err != nil {
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(bytes.TrimSpace(out), &s); err != nil {
		return State{}, fmt.Errorf("parse docker inspect state: %w", err)
	}
	return s, nil
}

func (c *CLI) ContainerNetworks(ctx context.Context, container string) (map[string]ContainerNetwork, error) {
	out, err := c.Output(ctx, "inspect", "--format", "{{json .NetworkSettings.Networks}}", container)
	if err != nil {
		return nil, err
	}
	var networks map[string]ContainerNetwork
	if err := json.Unmarshal(bytes.TrimSpace(out), &networks); err != nil {
		return nil, fmt.Errorf("parse docker inspect networks: %w", err)
	}
	if networks == nil {
		networks = map[string]ContainerNetwork{}
	}
	return networks, nil
}

func (c *CLI) ContainerLabels(ctx context.Context, container string) (map[string]string, error) {
	out, err := c.Output(ctx, "inspect", "--format", "{{json .Config.Labels}}", container)
	if err != nil {
		return nil, err
	}
	var labels map[string]string
	if err := json.Unmarshal(bytes.TrimSpace(out), &labels); err != nil {
		return nil, fmt.Errorf("parse docker inspect labels: %w", err)
	}
	if labels == nil {
		labels = map[string]string{}
	}
	return labels, nil
}

func (c *CLI) RunningContainerIDsWithLabel(ctx context.Context, key, value string) ([]string, error) {
	out, err := c.Output(ctx, "ps", "-q", "--filter", "label="+key+"="+value)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, line := range strings.Split(string(out), "\n") {
		if id := strings.TrimSpace(line); id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (c *CLI) NetworkConnect(ctx context.Context, network, container string, aliases ...string) error {
	args := []string{"network", "connect"}
	for _, alias := range aliases {
		if alias != "" {
			args = append(args, "--alias", alias)
		}
	}
	args = append(args, network, container)
	return c.Run(ctx, args...)
}

func (c *CLI) NetworkDisconnect(ctx context.Context, network, container string) error {
	return c.Run(ctx, "network", "disconnect", network, container)
}

func (c *CLI) WaitHealthy(ctx context.Context, projectDir, project string, files []string, service string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		id, err := c.ContainerID(ctx, projectDir, project, files, service)
		if err == nil {
			state, inspectErr := c.Inspect(ctx, id)
			if inspectErr == nil {
				if !state.Running && state.Status != "created" {
					return fmt.Errorf("service %s exited with code %d before becoming ready", service, state.ExitCode)
				}
				if state.Health == nil || state.Health.Status == "healthy" {
					if state.Running {
						return nil
					}
				}
				if state.Health != nil && state.Health.Status == "unhealthy" {
					return fmt.Errorf("service %s is unhealthy; run serve logs %s", service, service)
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for service %s to become ready; run serve logs %s", service, service)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(750 * time.Millisecond):
		}
	}
}

func (c *CLI) WaitStopped(ctx context.Context, projectDir, project string, files []string, service string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		id, err := c.ContainerID(ctx, projectDir, project, files, service)
		if err == nil {
			state, inspectErr := c.Inspect(ctx, id)
			if inspectErr == nil && !state.Running {
				if state.ExitCode != 0 {
					return fmt.Errorf("one-shot service %s failed with exit code %d; run serve logs %s", service, state.ExitCode, service)
				}
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s", service)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *CLI) NetworkExists(ctx context.Context, name string) (bool, error) {
	_, err := c.Output(ctx, "network", "inspect", name)
	if err != nil {
		var cmdErr *CommandError
		if errors.As(err, &cmdErr) && strings.Contains(strings.ToLower(cmdErr.Stderr), "not found") {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (c *CLI) ImageExists(ctx context.Context, tag string) (bool, error) {
	_, err := c.Output(ctx, "image", "inspect", tag)
	if err != nil {
		var cmdErr *CommandError
		if errors.As(err, &cmdErr) && cmdErr.Code != 0 {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

type PortListener struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}

func (c *CLI) PublishedPorts(ctx context.Context, container string) (map[string][]PortListener, error) {
	out, err := c.Output(ctx, "inspect", "--format", "{{json .NetworkSettings.Ports}}", container)
	if err != nil {
		return nil, err
	}
	var ports map[string][]PortListener
	if err := json.Unmarshal(bytes.TrimSpace(out), &ports); err != nil {
		return nil, err
	}
	return ports, nil
}

type Container struct {
	ID         string `json:"ID"`
	Name       string `json:"Name"`
	Service    string `json:"Service"`
	State      string `json:"State"`
	Status     string `json:"Status"`
	Health     string `json:"Health"`
	ExitCode   int    `json:"ExitCode"`
	Publishers []struct {
		URL           string `json:"URL"`
		TargetPort    int    `json:"TargetPort"`
		PublishedPort int    `json:"PublishedPort"`
		Protocol      string `json:"Protocol"`
	} `json:"Publishers"`
}

func (c *CLI) ComposePS(ctx context.Context, projectDir, project string, files []string, all bool) ([]Container, error) {
	args := []string{"ps", "--format", "json"}
	if all {
		args = append(args, "--all")
	}
	out, err := c.ComposeOutput(ctx, projectDir, project, files, args...)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return nil, nil
	}
	// Compose V2 has emitted both a JSON array and newline-delimited objects.
	if trimmed[0] == '[' {
		var list []Container
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, fmt.Errorf("parse docker compose ps: %w", err)
		}
		return list, nil
	}
	var list []Container
	for _, line := range bytes.Split(trimmed, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var c Container
		if err := json.Unmarshal(line, &c); err != nil {
			return nil, fmt.Errorf("parse docker compose ps: %w", err)
		}
		list = append(list, c)
	}
	return list, nil
}

func (c *CLI) ComposeLogs(ctx context.Context, projectDir, project string, files []string, follow bool, tail string, services ...string) error {
	args := []string{"logs"}
	if follow {
		args = append(args, "--follow")
	}
	if tail != "" {
		args = append(args, "--tail", tail)
	}
	args = append(args, services...)
	return c.ComposeInteractive(ctx, projectDir, project, files, args...)
}

func (c *CLI) ComposeLogsOutput(ctx context.Context, projectDir, project string, files []string, tail string, services ...string) ([]byte, error) {
	args := []string{"logs", "--no-color"}
	if tail != "" {
		args = append(args, "--tail", tail)
	}
	args = append(args, services...)
	return c.CombinedOutput(ctx, ComposeArgs(projectDir, project, files, args...)...)
}

func (c *CLI) ComposeExec(ctx context.Context, projectDir, project string, files []string, service string, tty bool, command ...string) error {
	args := []string{"exec"}
	if !tty {
		args = append(args, "-T")
	}
	args = append(args, service)
	args = append(args, command...)
	if tty {
		return c.ComposeInteractive(ctx, projectDir, project, files, args...)
	}
	return c.Compose(ctx, projectDir, project, files, args...)
}

func (c *CLI) ComposeExecOutput(ctx context.Context, projectDir, project string, files []string, service string, command ...string) ([]byte, error) {
	args := []string{"exec", "-T", service}
	args = append(args, command...)
	return c.ComposeOutput(ctx, projectDir, project, files, args...)
}

func (c *CLI) ComposeExecInput(ctx context.Context, projectDir, project string, files []string, service string, stdin io.Reader, command ...string) error {
	args := []string{"exec", "-T", service}
	args = append(args, command...)
	return c.run(ctx, stdin, c.Stdout, c.Stderr, ComposeArgs(projectDir, project, files, args...)...)
}

type RunOptions struct {
	User    string
	Env     map[string]string
	Volumes []string
	Workdir string
}

func (c *CLI) ComposeRun(ctx context.Context, projectDir, project string, files []string, service string, noDeps bool, user string, command ...string) error {
	return c.ComposeRunWith(ctx, projectDir, project, files, service, noDeps, RunOptions{User: user}, command...)
}

func (c *CLI) ComposeRunWith(ctx context.Context, projectDir, project string, files []string, service string, noDeps bool, opts RunOptions, command ...string) error {
	args := []string{"run", "--rm"}
	if noDeps {
		args = append(args, "--no-deps")
	}
	if opts.User != "" {
		args = append(args, "--user", opts.User)
	}
	if opts.Workdir != "" {
		args = append(args, "--workdir", opts.Workdir)
	}
	keys := make([]string, 0, len(opts.Env))
	for key := range opts.Env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		args = append(args, "-e", key+"="+opts.Env[key])
	}
	for _, volume := range opts.Volumes {
		args = append(args, "-v", volume)
	}
	args = append(args, service)
	args = append(args, command...)
	return c.ComposeInteractive(ctx, projectDir, project, files, args...)
}

func (c *CLI) ComposeBuild(ctx context.Context, projectDir, project string, files []string, services ...string) error {
	args := append([]string{"build"}, services...)
	return c.Compose(ctx, projectDir, project, files, args...)
}

func (c *CLI) ComposeExecUser(ctx context.Context, projectDir, project string, files []string, service, user string, command ...string) error {
	args := []string{"exec", "-T", "--user", user, service}
	args = append(args, command...)
	return c.Compose(ctx, projectDir, project, files, args...)
}
