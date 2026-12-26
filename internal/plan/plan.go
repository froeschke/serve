package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	LevelInfo  = "info"
	LevelWarn  = "warn"
	LevelError = "error"
)

const ProxyNetwork = "serve-proxy"

func ProxyAlias(projectID, serviceID string) string {
	alias := strings.Trim(strings.ToLower(projectID+"-"+serviceID), "-")
	if alias == "" {
		alias = "serve"
	}
	if len(alias) <= 63 {
		return alias
	}
	sum := sha256.Sum256([]byte(alias))
	suffix := hex.EncodeToString(sum[:4])
	keep := 63 - len(suffix) - 1
	alias = strings.TrimRight(alias[:keep], "-")
	if alias == "" {
		return suffix
	}
	return alias + "-" + suffix
}

type Diagnostic struct {
	Level   string `json:"level" yaml:"level"`
	Code    string `json:"code" yaml:"code"`
	Message string `json:"message" yaml:"message"`
	Fix     string `json:"fix,omitempty" yaml:"fix,omitempty"`
}

func (d Diagnostic) String() string {
	if d.Fix != "" {
		return fmt.Sprintf("%s: %s (%s)", d.Level, d.Message, d.Fix)
	}
	return fmt.Sprintf("%s: %s", d.Level, d.Message)
}

type ProxyRoute struct {
	Domain    string `json:"domain" yaml:"domain"`
	Port      int    `json:"port" yaml:"port"`
	Websocket bool   `json:"websocket,omitempty" yaml:"websocket,omitempty"`
	Path      string `json:"path,omitempty" yaml:"path,omitempty"`
}

type Healthcheck struct {
	Test        []string `json:"test" yaml:"test"`
	Interval    string   `json:"interval" yaml:"interval"`
	Timeout     string   `json:"timeout" yaml:"timeout"`
	Retries     int      `json:"retries" yaml:"retries"`
	StartPeriod string   `json:"startPeriod,omitempty" yaml:"startPeriod,omitempty"`
	Disable     bool     `json:"disable,omitempty" yaml:"disable,omitempty"`
}

type VolumePlan struct {
	Key      string `json:"key,omitempty" yaml:"key,omitempty"`
	Name     string `json:"name,omitempty" yaml:"name,omitempty"`
	Source   string `json:"source,omitempty" yaml:"source,omitempty"`
	Target   string `json:"target" yaml:"target"`
	ReadOnly bool   `json:"readOnly,omitempty" yaml:"readOnly,omitempty"`
}

type ServicePlan struct {
	ID           string            `json:"id" yaml:"id"`
	Kind         string            `json:"kind" yaml:"kind"`
	Image        string            `json:"image,omitempty" yaml:"image,omitempty"`
	Build        bool              `json:"build,omitempty" yaml:"build,omitempty"`
	BuildContext string            `json:"buildContext,omitempty" yaml:"buildContext,omitempty"`
	Dockerfile   string            `json:"dockerfile,omitempty" yaml:"dockerfile,omitempty"`
	Command      []string          `json:"command,omitempty" yaml:"command,omitempty"`
	Entrypoint   []string          `json:"entrypoint,omitempty" yaml:"entrypoint,omitempty"`
	User         string            `json:"user,omitempty" yaml:"user,omitempty"`
	WorkingDir   string            `json:"workingDir,omitempty" yaml:"workingDir,omitempty"`
	Environment  map[string]string `json:"environment,omitempty" yaml:"environment,omitempty"`
	Ports        []string          `json:"ports,omitempty" yaml:"ports,omitempty"`
	Volumes      []VolumePlan      `json:"volumes,omitempty" yaml:"volumes,omitempty"`
	DependsOn    []string          `json:"dependsOn,omitempty" yaml:"dependsOn,omitempty"`
	Healthcheck  *Healthcheck      `json:"healthcheck,omitempty" yaml:"healthcheck,omitempty"`
	Restart      string            `json:"restart,omitempty" yaml:"restart,omitempty"`
	StopGrace    string            `json:"stopGracePeriod,omitempty" yaml:"stopGracePeriod,omitempty"`
	Networks     []string          `json:"networks,omitempty" yaml:"networks,omitempty"`
	Proxy        *ProxyRoute       `json:"proxy,omitempty" yaml:"proxy,omitempty"`
	ExtraHosts   []string          `json:"extraHosts,omitempty" yaml:"extraHosts,omitempty"`
	StdinOpen    bool              `json:"stdinOpen,omitempty" yaml:"stdinOpen,omitempty"`
	Tty          bool              `json:"tty,omitempty" yaml:"tty,omitempty"`
	Labels       map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Profiles     []string          `json:"profiles,omitempty" yaml:"profiles,omitempty"`
}

type PHPPlan struct {
	Version      string            `json:"version" yaml:"version"`
	Image        string            `json:"image" yaml:"image"`
	Extensions   []string          `json:"extensions" yaml:"extensions"`
	Strategies   map[string]string `json:"strategies,omitempty" yaml:"strategies,omitempty"`
	Dockerfile   string            `json:"dockerfile,omitempty" yaml:"dockerfile,omitempty"`
	BuildContext string            `json:"buildContext,omitempty" yaml:"buildContext,omitempty"`
	User         string            `json:"user,omitempty" yaml:"user,omitempty"`
}

type DatabasePlan struct {
	Driver     string `json:"driver" yaml:"driver"`
	Image      string `json:"image,omitempty" yaml:"image,omitempty"`
	Version    string `json:"version,omitempty" yaml:"version,omitempty"`
	Database   string `json:"database,omitempty" yaml:"database,omitempty"`
	User       string `json:"user,omitempty" yaml:"user,omitempty"`
	Password   string `json:"-" yaml:"-"`
	Volume     string `json:"volume,omitempty" yaml:"volume,omitempty"`
	SQLitePath string `json:"sqlitePath,omitempty" yaml:"sqlitePath,omitempty"`
	Port       int    `json:"port,omitempty" yaml:"port,omitempty"`
	Pgvector   bool   `json:"pgvector,omitempty" yaml:"pgvector,omitempty"`
	ExposePort bool   `json:"exposePort,omitempty" yaml:"exposePort,omitempty"`
	HostPort   int    `json:"hostPort,omitempty" yaml:"hostPort,omitempty"`
	Remote     bool   `json:"remote,omitempty" yaml:"remote,omitempty"`
	RemoteURL  string `json:"remoteUrl,omitempty" yaml:"remoteUrl,omitempty"`
	ServiceID  string `json:"serviceId,omitempty" yaml:"serviceId,omitempty"`
}

type NodePlan struct {
	Enabled        bool   `json:"enabled" yaml:"enabled"`
	Version        string `json:"version,omitempty" yaml:"version,omitempty"`
	PackageManager string `json:"packageManager,omitempty" yaml:"packageManager,omitempty"`
	Script         string `json:"script,omitempty" yaml:"script,omitempty"`
	Directory      string `json:"directory,omitempty" yaml:"directory,omitempty"`
	Framework      string `json:"framework,omitempty" yaml:"framework,omitempty"`
	DevServer      string `json:"devServer,omitempty" yaml:"devServer,omitempty"`
	Port           int    `json:"port,omitempty" yaml:"port,omitempty"`
	Name           string `json:"name,omitempty" yaml:"name,omitempty"`
	Domain         string `json:"domain,omitempty" yaml:"domain,omitempty"`
	ViteConfig     string `json:"viteConfig,omitempty" yaml:"viteConfig,omitempty"`
	Lockfile       string `json:"lockfile,omitempty" yaml:"lockfile,omitempty"`
}

type MailpitPlan struct {
	Enabled bool   `json:"enabled" yaml:"enabled"`
	Domain  string `json:"domain,omitempty" yaml:"domain,omitempty"`
}

type FlociPlan struct {
	Enabled  bool   `json:"enabled" yaml:"enabled"`
	Domain   string `json:"domain,omitempty" yaml:"domain,omitempty"`
	Bucket   string `json:"bucket,omitempty" yaml:"bucket,omitempty"`
	Volume   string `json:"volume,omitempty" yaml:"volume,omitempty"`
	Image    string `json:"image,omitempty" yaml:"image,omitempty"`
	InitDone bool   `json:"initDone,omitempty" yaml:"initDone,omitempty"`
}

type QueuePlan struct {
	Enabled bool     `json:"enabled" yaml:"enabled"`
	Workers int      `json:"workers" yaml:"workers"`
	Command []string `json:"command,omitempty" yaml:"command,omitempty"`
	Horizon bool     `json:"horizon,omitempty" yaml:"horizon,omitempty"`
	Driver  string   `json:"driver,omitempty" yaml:"driver,omitempty"`
}

type SchedulerPlan struct {
	Enabled bool `json:"enabled" yaml:"enabled"`
}

type RedisPlan struct {
	Enabled bool     `json:"enabled" yaml:"enabled"`
	Volume  string   `json:"volume,omitempty" yaml:"volume,omitempty"`
	Reasons []string `json:"reasons,omitempty" yaml:"reasons,omitempty"`
}

type RuntimePlan struct {
	ProjectID    string            `json:"projectId" yaml:"projectId"`
	RepositoryID string            `json:"repositoryId,omitempty" yaml:"repositoryId,omitempty"`
	WorkspaceID  string            `json:"workspaceId,omitempty" yaml:"workspaceId,omitempty"`
	Root         string            `json:"root" yaml:"root"`
	Framework    string            `json:"framework" yaml:"framework"`
	Domain       string            `json:"domain" yaml:"domain"`
	Slug         string            `json:"slug" yaml:"slug"`
	Primary      bool              `json:"primary" yaml:"primary"`
	UID          int               `json:"uid" yaml:"uid"`
	GID          int               `json:"gid" yaml:"gid"`
	Services     []ServicePlan     `json:"services" yaml:"services"`
	Environment  map[string]string `json:"environment,omitempty" yaml:"environment,omitempty"`
	ComposeFiles []string          `json:"composeFiles,omitempty" yaml:"composeFiles,omitempty"`
	Diagnostics  []Diagnostic      `json:"diagnostics,omitempty" yaml:"diagnostics,omitempty"`
	URLs         map[string]string `json:"urls,omitempty" yaml:"urls,omitempty"`
	PHP          PHPPlan           `json:"php" yaml:"php"`
	Database     DatabasePlan      `json:"database" yaml:"database"`
	Node         NodePlan          `json:"node" yaml:"node"`
	Mailpit      MailpitPlan       `json:"mailpit" yaml:"mailpit"`
	Floci        FlociPlan         `json:"floci" yaml:"floci"`
	Queue        QueuePlan         `json:"queue" yaml:"queue"`
	Scheduler    SchedulerPlan     `json:"scheduler" yaml:"scheduler"`
	Redis        RedisPlan         `json:"redis" yaml:"redis"`
	ComposePath  string            `json:"composePath,omitempty" yaml:"composePath,omitempty"`
	Generated    map[string]string `json:"generated,omitempty" yaml:"generated,omitempty"`
}

func (p *RuntimePlan) Service(id string) *ServicePlan {
	for i := range p.Services {
		if p.Services[i].ID == id {
			return &p.Services[i]
		}
	}
	return nil
}

func (p *RuntimePlan) HasService(id string) bool { return p.Service(id) != nil }

func (p *RuntimePlan) AppURL() string { return p.URLs["app"] }

func (p *RuntimePlan) Redacted() *RuntimePlan {
	clone := *p
	clone.Environment = redactMap(p.Environment)
	clone.Services = make([]ServicePlan, len(p.Services))
	for i, svc := range p.Services {
		clone.Services[i] = svc
		clone.Services[i].Environment = redactMap(svc.Environment)
	}
	return &clone
}

func redactMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		if secretKey(key) {
			out[key] = "********"
			continue
		}
		out[key] = redactURL(value)
	}
	return out
}

func RedactEnvironment(in map[string]string) map[string]string { return redactMap(in) }

func secretKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, marker := range []string{"PASSWORD", "PASSWD", "SECRET", "TOKEN", "PRIVATE", "APP_KEY", "AUTH"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func redactURL(value string) string {
	idx := strings.Index(value, "://")
	if idx < 0 {
		return value
	}
	rest := value[idx+3:]
	at := strings.IndexByte(rest, '@')
	if at < 0 {
		return value
	}
	userinfo := rest[:at]
	if colon := strings.IndexByte(userinfo, ':'); colon >= 0 {
		return value[:idx+3] + userinfo[:colon] + ":********" + rest[at:]
	}
	return value
}
