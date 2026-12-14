package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type Toggle string

const (
	Auto  Toggle = "auto"
	True  Toggle = "true"
	False Toggle = "false"
)

func (t *Toggle) UnmarshalYAML(value *yaml.Node) error {
	var raw string
	if err := value.Decode(&raw); err == nil {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "", "auto":
			*t = Auto
			return nil
		case "true", "yes", "on":
			*t = True
			return nil
		case "false", "no", "off":
			*t = False
			return nil
		}
	}
	var b bool
	if err := value.Decode(&b); err == nil {
		if b {
			*t = True
		} else {
			*t = False
		}
		return nil
	}
	return fmt.Errorf("line %d: expected auto, true or false", value.Line)
}

func (t Toggle) MarshalYAML() (any, error) {
	if t == "" {
		return string(Auto), nil
	}
	return string(t), nil
}

func (t Toggle) Value(detected bool) bool {
	switch t {
	case True:
		return true
	case False:
		return false
	default:
		return detected
	}
}

type Project struct {
	Version   int               `yaml:"version"`
	Name      string            `yaml:"name,omitempty"`
	Framework string            `yaml:"framework,omitempty"`
	Domain    string            `yaml:"domain,omitempty"`
	PHP       PHP               `yaml:"php,omitempty"`
	Node      Node              `yaml:"node,omitempty"`
	Services  Services          `yaml:"services,omitempty"`
	Routing   Routing           `yaml:"routing,omitempty"`
	Workspace Workspace         `yaml:"workspace,omitempty"`
	Env       map[string]string `yaml:"env,omitempty"`
	Compose   Compose           `yaml:"compose,omitempty"`
}

type PHP struct {
	Version    string   `yaml:"version,omitempty"`
	Extensions []string `yaml:"extensions,omitempty"`
	Dockerfile string   `yaml:"dockerfile,omitempty"`
}

type Node struct {
	Enabled        Toggle `yaml:"enabled,omitempty"`
	Version        string `yaml:"version,omitempty"`
	PackageManager string `yaml:"package_manager,omitempty"`
	Script         string `yaml:"script,omitempty"`
	Directory      string `yaml:"directory,omitempty"`
	DevServer      string `yaml:"dev_server,omitempty"`
	Port           int    `yaml:"port,omitempty"`
}

type Services struct {
	Database  Database  `yaml:"database,omitempty"`
	Redis     Redis     `yaml:"redis,omitempty"`
	Mailpit   Mailpit   `yaml:"mailpit,omitempty"`
	Floci     Floci     `yaml:"floci,omitempty"`
	Queue     Queue     `yaml:"queue,omitempty"`
	Scheduler Scheduler `yaml:"scheduler,omitempty"`
}

type Database struct {
	Driver     string `yaml:"driver,omitempty"`
	Version    string `yaml:"version,omitempty"`
	Database   string `yaml:"database,omitempty"`
	Pgvector   Toggle `yaml:"pgvector,omitempty"`
	ExposePort bool   `yaml:"expose_port,omitempty"`
	Port       int    `yaml:"port,omitempty"`
}

type Redis struct {
	Enabled Toggle `yaml:"enabled,omitempty"`
}

type Mailpit struct {
	Enabled Toggle `yaml:"enabled,omitempty"`
}

type Floci struct {
	Enabled Toggle `yaml:"enabled,omitempty"`
	Bucket  string `yaml:"bucket,omitempty"`
}

type Queue struct {
	Enabled Toggle `yaml:"enabled,omitempty"`
	Workers int    `yaml:"workers,omitempty"`
	Command string `yaml:"command,omitempty"`
}

type Scheduler struct {
	Enabled Toggle `yaml:"enabled,omitempty"`
}

type Routing struct {
	HTTPS             Toggle   `yaml:"https,omitempty"`
	AdditionalDomains []string `yaml:"additional_domains,omitempty"`
}

type Workspace struct {
	CloneData           Toggle   `yaml:"clone_data,omitempty"`
	CloneUploads        Toggle   `yaml:"clone_uploads,omitempty"`
	CloneS3             Toggle   `yaml:"clone_s3,omitempty"`
	BackgroundProcesses Toggle   `yaml:"background_processes,omitempty"`
	PostClone           []string `yaml:"post_clone,omitempty"`
	Path                string   `yaml:"path,omitempty"`
}

type Compose struct {
	Files []string `yaml:"files,omitempty"`
}

func DefaultProject() Project {
	return Project{
		Version: 1,
		Services: Services{
			Database:  Database{Pgvector: Auto},
			Redis:     Redis{Enabled: Auto},
			Mailpit:   Mailpit{Enabled: Auto},
			Floci:     Floci{Enabled: Auto},
			Queue:     Queue{Enabled: Auto},
			Scheduler: Scheduler{Enabled: Auto},
		},
		Routing:   Routing{HTTPS: Auto},
		Workspace: Workspace{CloneData: Auto, CloneUploads: Auto, CloneS3: Auto, BackgroundProcesses: Auto},
		Node:      Node{Enabled: Auto},
	}
}

func LoadProject(root string) (Project, string, error) {
	path := filepath.Join(root, "serve.yaml")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultProject(), "", nil
	}
	if err != nil {
		return Project{}, path, fmt.Errorf("read %s: %w", path, err)
	}
	cfg := DefaultProject()
	if err := strictUnmarshal(b, &cfg, path); err != nil {
		return Project{}, path, err
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if cfg.Version != 1 {
		return Project{}, path, fmt.Errorf("%s: unsupported version %d (Serve supports version 1)", path, cfg.Version)
	}
	if err := cfg.Validate(root); err != nil {
		return Project{}, path, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, path, nil
}

func Parse(data []byte, source string) (Project, error) {
	cfg := DefaultProject()
	if err := strictUnmarshal(data, &cfg, source); err != nil {
		return Project{}, err
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if cfg.Version != 1 {
		return Project{}, fmt.Errorf("%s: unsupported version %d", source, cfg.Version)
	}
	if err := cfg.Validate(filepath.Dir(source)); err != nil {
		return Project{}, fmt.Errorf("%s: %w", source, err)
	}
	return cfg, nil
}

func strictUnmarshal(data []byte, out any, source string) error {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	if len(root.Content) > 0 {
		if err := checkKeys(root.Content[0], "", source); err != nil {
			return err
		}
	}
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil && !errors.Is(err, os.ErrClosed) {
		return fmt.Errorf("%s: %w", source, err)
	}
	return nil
}

var knownKeys = map[string]map[string]bool{
	"":                   set("version", "name", "framework", "domain", "php", "node", "services", "routing", "workspace", "env", "compose"),
	"php":                set("version", "extensions", "dockerfile"),
	"node":               set("enabled", "version", "package_manager", "script", "directory", "dev_server", "port"),
	"services":           set("database", "redis", "mailpit", "floci", "queue", "scheduler"),
	"services.database":  set("driver", "version", "database", "pgvector", "expose_port", "port"),
	"services.redis":     set("enabled"),
	"services.mailpit":   set("enabled"),
	"services.floci":     set("enabled", "bucket"),
	"services.queue":     set("enabled", "workers", "command"),
	"services.scheduler": set("enabled"),
	"routing":            set("https", "additional_domains"),
	"workspace":          set("clone_data", "clone_uploads", "clone_s3", "background_processes", "post_clone", "path"),
	"compose":            set("files"),
}

func set(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

func checkKeys(node *yaml.Node, path, source string) error {
	if node.Kind == yaml.DocumentNode {
		if len(node.Content) == 0 {
			return nil
		}
		return checkKeys(node.Content[0], path, source)
	}
	if node.Kind != yaml.MappingNode {
		return nil
	}
	if path == "env" {
		return nil
	}
	allowed, ok := knownKeys[path]
	if !ok {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode, valueNode := node.Content[i], node.Content[i+1]
		key := keyNode.Value
		if !allowed[key] {
			hint := ""
			if suggestion := closestKey(key, allowed); suggestion != "" {
				hint = fmt.Sprintf(" (did you mean %q?)", suggestion)
			}
			return fmt.Errorf("%s:%d: unknown key %q in %s%s", source, keyNode.Line, key, displayPath(path), hint)
		}
		childPath := key
		if path != "" {
			childPath = path + "." + key
		}
		if err := checkKeys(valueNode, childPath, source); err != nil {
			return err
		}
	}
	return nil
}

func displayPath(path string) string {
	if path == "" {
		return "serve.yaml"
	}
	return path
}

func closestKey(input string, allowed map[string]bool) string {
	best, bestDist := "", 3
	for key := range allowed {
		d := levenshtein(strings.ToLower(input), key)
		if d < bestDist {
			best, bestDist = key, d
		}
	}
	return best
}

func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

var (
	domainPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.localhost$`)
	extensionPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	versionPattern   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
)

func (c *Project) Validate(root string) error {
	if c.Framework != "" && c.Framework != "laravel" && c.Framework != "node" {
		return fmt.Errorf("unsupported framework %q (supported: laravel, node)", c.Framework)
	}
	if c.Name != "" && strings.ContainsAny(c.Name, "/\\") {
		return fmt.Errorf("name must not contain path separators")
	}
	if c.Domain != "" && !domainPattern.MatchString(c.Domain) {
		return fmt.Errorf("domain %q must be a single label under .localhost (for example shop.localhost)", c.Domain)
	}
	for _, d := range c.Routing.AdditionalDomains {
		if !domainPattern.MatchString(d) {
			return fmt.Errorf("additional domain %q must be a single label under .localhost", d)
		}
	}
	if c.PHP.Version != "" && !versionPattern.MatchString(c.PHP.Version) {
		return fmt.Errorf("php.version %q must look like 8.3", c.PHP.Version)
	}
	for _, ext := range c.PHP.Extensions {
		if !extensionPattern.MatchString(ext) {
			return fmt.Errorf("invalid PHP extension name %q", ext)
		}
	}
	if c.PHP.Dockerfile != "" {
		if err := checkRelativeFile(root, c.PHP.Dockerfile, "php.dockerfile"); err != nil {
			return err
		}
	}
	if c.Node.Version != "" && !versionPattern.MatchString(strings.TrimPrefix(c.Node.Version, "v")) {
		return fmt.Errorf("node.version %q must be a major version such as 22", c.Node.Version)
	}
	switch c.Node.PackageManager {
	case "", "npm", "pnpm", "yarn", "bun":
	default:
		return fmt.Errorf("node.package_manager %q is not supported (npm, pnpm, yarn, bun)", c.Node.PackageManager)
	}
	switch c.Node.DevServer {
	case "", "auto", "vite", "node":
	default:
		return fmt.Errorf("node.dev_server %q is not supported (auto, vite, node)", c.Node.DevServer)
	}
	if c.Node.Port < 0 || c.Node.Port > 65535 {
		return fmt.Errorf("node.port is out of range")
	}
	if c.Node.Directory != "" {
		if err := checkRelativeDir(root, c.Node.Directory, "node.directory"); err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(root, c.Node.Directory, "package.json")); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("node.directory %q does not contain package.json", c.Node.Directory)
			}
			return fmt.Errorf("node.directory %q: %w", c.Node.Directory, err)
		}
	}
	switch c.Services.Database.Driver {
	case "", "sqlite", "mysql", "mariadb", "postgres", "postgresql", "pgsql", "none":
	default:
		return fmt.Errorf("services.database.driver %q is not supported (sqlite, mysql, mariadb, postgres, none)", c.Services.Database.Driver)
	}
	if c.Services.Database.Version != "" && !versionPattern.MatchString(c.Services.Database.Version) {
		return fmt.Errorf("services.database.version %q must be numeric", c.Services.Database.Version)
	}
	if c.Services.Database.Pgvector == True {
		switch NormalizeDatabaseDriver(c.Services.Database.Driver) {
		case "", "postgres":
		default:
			return fmt.Errorf("services.database.pgvector requires the postgres driver")
		}
	}
	if c.Services.Database.Port < 0 || c.Services.Database.Port > 65535 {
		return fmt.Errorf("services.database.port is out of range")
	}
	if c.Services.Queue.Workers < 0 {
		return fmt.Errorf("services.queue.workers must be zero or greater")
	}
	if c.Services.Floci.Bucket != "" && !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`).MatchString(c.Services.Floci.Bucket) {
		return fmt.Errorf("services.floci.bucket %q is not a valid S3 bucket name", c.Services.Floci.Bucket)
	}
	if c.Workspace.Path != "" && strings.Contains(c.Workspace.Path, "..") {
		return fmt.Errorf("workspace.path must not contain ..")
	}
	for _, file := range c.Compose.Files {
		if err := checkRelativeFile(root, file, "compose.files"); err != nil {
			return err
		}
	}
	for key := range c.Env {
		if !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(key) {
			return fmt.Errorf("invalid env key %q", key)
		}
	}
	return nil
}

func checkRelativeDir(root, rel, field string) error {
	if filepath.IsAbs(rel) {
		return fmt.Errorf("%s must be relative to the project root", field)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s must stay inside the project root", field)
	}
	info, err := os.Stat(filepath.Join(root, clean))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s %q does not exist", field, rel)
		}
		return fmt.Errorf("%s %q: %w", field, rel, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s %q is not a directory", field, rel)
	}
	return nil
}

func checkRelativeFile(root, rel, field string) error {
	if filepath.IsAbs(rel) {
		return fmt.Errorf("%s must be relative to the project root", field)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s must stay inside the project root", field)
	}
	info, err := os.Stat(filepath.Join(root, clean))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s %q does not exist", field, rel)
		}
		return fmt.Errorf("%s %q: %w", field, rel, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s %q is a directory, expected a file", field, rel)
	}
	return nil
}

func (c *Project) ComposeFiles(root string) []string {
	var out []string
	for _, f := range c.Compose.Files {
		out = append(out, filepath.Join(root, f))
	}
	return out
}

func NormalizeDatabaseDriver(driver string) string {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "postgresql", "pgsql", "postgres":
		return "postgres"
	case "mariadb":
		return "mariadb"
	case "mysql":
		return "mysql"
	case "sqlite", "sqlite3":
		return "sqlite"
	case "none", "false", "off":
		return "none"
	default:
		return strings.ToLower(strings.TrimSpace(driver))
	}
}
