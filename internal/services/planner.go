package services

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/froeschke/serve/internal/composer"
	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/framework"
	"github.com/froeschke/serve/internal/node"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/state"
)

type Options struct {
	Root         string
	ProjectID    string
	RepositoryID string
	WorkspaceID  string
	Slug         string
	Domain       string
	Primary      bool
	Config       config.Project
	Global       config.Global
	Requirements framework.Requirements
	Paths        state.Paths
	Secrets      *state.Secrets
	UID          int
	GID          int
	BaseEnv      map[string]string
	AllowRemote  bool
}

func BuildPlan(opts Options) (*plan.RuntimePlan, error) {
	p := &plan.RuntimePlan{
		ProjectID:    opts.ProjectID,
		RepositoryID: opts.RepositoryID,
		WorkspaceID:  opts.WorkspaceID,
		Root:         opts.Root,
		Framework:    opts.Requirements.Framework,
		Domain:       opts.Domain,
		Slug:         opts.Slug,
		Primary:      opts.Primary,
		UID:          opts.UID,
		GID:          opts.GID,
		Environment:  map[string]string{},
		URLs:         map[string]string{},
		Diagnostics:  append([]plan.Diagnostic(nil), opts.Requirements.Diagnostics...),
		Generated:    map[string]string{},
	}
	if p.Framework == "" {
		p.Framework = "laravel"
	}
	if p.Domain == "" {
		p.Domain = p.Slug + ".localhost"
	}
	if p.Framework != "laravel" {
		return buildNodeProject(opts, p)
	}

	phpMinor, err := resolvePHP(opts.Config, opts.Global, opts.Requirements.PHPConstraints)
	if err != nil {
		return nil, err
	}
	phpImage, err := PHPImage(phpMinor)
	if err != nil {
		return nil, err
	}
	p.PHP = plan.PHPPlan{Version: phpMinor, Image: phpImage}

	db, err := planDatabase(opts)
	if err != nil {
		return nil, err
	}
	p.Database = db

	redisEnabled := opts.Config.Services.Redis.Enabled.Value(opts.Requirements.Redis.Used)
	p.Redis = plan.RedisPlan{Enabled: redisEnabled, Reasons: opts.Requirements.Redis.Reasons}
	if redisEnabled {
		p.Redis.Volume = opts.ProjectID + "_redis-data"
	}

	mailEnabled := opts.Config.Services.Mailpit.Enabled.Value(true)
	p.Mailpit = plan.MailpitPlan{Enabled: mailEnabled, Domain: serviceDomain(p.Domain, "mail")}

	flociEnabled := opts.Config.Services.Floci.Enabled.Value(opts.Requirements.S3)
	bucket := opts.Config.Services.Floci.Bucket
	if bucket == "" {
		bucket = sanitizeBucket(opts.Slug + "-local")
	}
	p.Floci = plan.FlociPlan{
		Enabled: flociEnabled,
		Domain:  serviceDomain(p.Domain, "s3"),
		Bucket:  bucket,
		Volume:  opts.ProjectID + "_floci-data",
		Image:   FlociImage,
	}

	nodePlan, err := planNode(opts)
	if err != nil {
		return nil, err
	}
	p.Node = nodePlan

	queue, err := planQueue(opts)
	if err != nil {
		return nil, err
	}
	p.Queue = queue
	p.Scheduler = plan.SchedulerPlan{Enabled: opts.Config.Services.Scheduler.Enabled.Value(opts.Requirements.Scheduler)}
	if !opts.Primary && opts.Config.Workspace.BackgroundProcesses == config.False {
		p.Queue.Enabled = false
		p.Scheduler.Enabled = false
		p.Diagnostics = append(p.Diagnostics, plan.Diagnostic{
			Level:   plan.LevelInfo,
			Code:    "workspace-background-disabled",
			Message: "queue workers and scheduler are disabled by workspace.background_processes",
			Fix:     "set workspace.background_processes: true in serve.yaml to enable them",
		})
	}

	detected := append([]string(nil), opts.Requirements.PHPExtensions...)
	detected = append(detected, ExtensionsForDatabase(db.Driver)...)
	if redisEnabled {
		detected = append(detected, "redis")
	}
	extensions, strategies, err := ResolveExtensions(detected, LaravelDefaults, opts.Config.PHP.Extensions)
	if err != nil {
		return nil, err
	}
	p.PHP.Extensions = extensions
	p.PHP.Strategies = strategies
	p.PHP.User = fmt.Sprintf("%d:%d", opts.UID, opts.GID)
	if opts.Config.PHP.Dockerfile != "" {
		p.PHP.Dockerfile = filepath.Join(opts.Root, opts.Config.PHP.Dockerfile)
		p.PHP.BuildContext = opts.Root
	} else {
		p.PHP.BuildContext = filepath.Join(opts.Paths.ProjectDir(opts.ProjectID), "php")
	}

	env := copyMap(opts.BaseEnv)
	applyDatabaseEnv(env, db, opts.Requirements.LaravelVersion)
	if redisEnabled {
		applyRedisEnv(env)
	}
	if mailEnabled {
		applyMailpitEnv(env)
	}
	if flociEnabled {
		applyFlociEnv(env, bucket, p.Floci.Domain)
	}
	applyAppEnv(env, p.Domain, p.Slug, p.Node, opts.Config)
	for k, v := range opts.Config.Env {
		env[k] = v
	}
	if !opts.Primary {

		applyAppEnv(env, p.Domain, p.Slug, p.Node, opts.Config)
		applyDatabaseEnv(env, db, opts.Requirements.LaravelVersion)
		if redisEnabled {
			applyRedisEnv(env)
		}
		if mailEnabled {
			applyMailpitEnv(env)
		}
		if flociEnabled {
			applyFlociEnv(env, bucket, p.Floci.Domain)
		}
	}

	if strings.TrimSpace(env["APP_KEY"]) == "" && opts.Secrets != nil {
		key, err := opts.Secrets.GetOrCreate(opts.Paths, opts.ProjectID, "app-key")
		if err != nil {
			return nil, err
		}
		env["APP_KEY"] = key
	}
	p.Environment = env

	p.URLs["app"] = "https://" + p.Domain
	if mailEnabled {
		p.URLs["mail"] = "https://" + p.Mailpit.Domain
	}
	if flociEnabled {
		p.URLs["s3"] = "https://" + p.Floci.Domain
	}
	if p.Node.Enabled && p.Node.DevServer != "" {
		name := p.Node.Name
		if name == "" {
			name = p.Node.DevServer
		}
		p.URLs[name] = "https://" + p.Node.Domain
	}
	if opts.Config.Routing.HTTPS == config.False {
		p.Diagnostics = append(p.Diagnostics, plan.Diagnostic{
			Level:   plan.LevelWarn,
			Code:    "https-required",
			Message: "Serve v1 always serves projects over trusted HTTPS; routing.https=false is ignored",
		})
	}

	projectDir := opts.Paths.ProjectDir(opts.ProjectID)
	p.ComposePath = filepath.Join(projectDir, "compose.yaml")
	p.Generated["php-dockerfile"] = filepath.Join(projectDir, "php", "Dockerfile")
	p.Generated["php-ini"] = filepath.Join(projectDir, "php", "php.ini")
	p.Generated["fpm-conf"] = filepath.Join(projectDir, "php", "www.conf")
	p.Generated["nginx-conf"] = filepath.Join(projectDir, "nginx", "default.conf")
	p.Generated["vite-wrapper"] = filepath.Join(projectDir, "vite", "vite-server.mjs")
	if db.Pgvector {
		p.Generated["pgvector-init"] = filepath.Join(projectDir, "db", "pgvector.sql")
	}

	p.Services = buildServices(opts, p)

	if err := validatePlan(p); err != nil {
		return nil, err
	}
	return p, nil
}

func buildNodeProject(opts Options, p *plan.RuntimePlan) (*plan.RuntimePlan, error) {
	if err := rejectNodeOverrides(opts.Config); err != nil {
		return nil, err
	}
	nodePlan, err := planNode(opts)
	if err != nil {
		return nil, err
	}
	if !nodePlan.Enabled || nodePlan.DevServer == "" {
		return nil, fmt.Errorf("a node project runs its package.json dev script, but no dev server was detected; add a dev script or remove node.enabled from serve.yaml")
	}
	p.Node = nodePlan
	p.Node.Domain = p.Domain

	env := copyMap(opts.BaseEnv)
	for k, v := range opts.Config.Env {
		env[k] = v
	}
	p.Environment = env

	p.URLs["app"] = "https://" + p.Domain
	if opts.Config.Routing.HTTPS == config.False {
		p.Diagnostics = append(p.Diagnostics, plan.Diagnostic{
			Level:   plan.LevelWarn,
			Code:    "https-required",
			Message: "Serve v1 always serves projects over trusted HTTPS; routing.https=false is ignored",
		})
	}

	projectDir := opts.Paths.ProjectDir(opts.ProjectID)
	p.ComposePath = filepath.Join(projectDir, "compose.yaml")

	p.Services = buildNodeProjectServices(opts, p)

	if err := validatePlan(p); err != nil {
		return nil, err
	}
	return p, nil
}

// rejectNodeOverrides fails planning instead of silently ignoring Laravel-only
// settings on a node project.
func rejectNodeOverrides(cfg config.Project) error {
	php := []string{}
	if cfg.PHP.Version != "" {
		php = append(php, "php.version")
	}
	if len(cfg.PHP.Extensions) > 0 {
		php = append(php, "php.extensions")
	}
	if cfg.PHP.Dockerfile != "" {
		php = append(php, "php.dockerfile")
	}
	if len(php) > 0 {
		return fmt.Errorf("%s apply to Laravel projects only; remove them from a node project's serve.yaml", strings.Join(php, ", "))
	}
	db := cfg.Services.Database
	if db.Driver != "" || db.Version != "" || db.Database != "" || db.ExposePort || db.Pgvector == config.True {
		return fmt.Errorf("services.database is not planned for node projects (only the dev server runs); remove it from serve.yaml")
	}
	for name, enabled := range map[string]config.Toggle{
		"services.redis.enabled":     cfg.Services.Redis.Enabled,
		"services.mailpit.enabled":   cfg.Services.Mailpit.Enabled,
		"services.floci.enabled":     cfg.Services.Floci.Enabled,
		"services.queue.enabled":     cfg.Services.Queue.Enabled,
		"services.scheduler.enabled": cfg.Services.Scheduler.Enabled,
	} {
		if enabled == config.True {
			return fmt.Errorf("%s is not planned for node projects (only the dev server runs); remove it from serve.yaml", name)
		}
	}
	if cfg.Node.DevServer == "vite" {
		return fmt.Errorf("node.dev_server: vite is Laravel's Vite integration; a node project always runs its own dev script")
	}
	return nil
}

func buildNodeProjectServices(opts Options, p *plan.RuntimePlan) []plan.ServicePlan {
	labels := func(extra map[string]string) map[string]string {
		out := map[string]string{"dev.serve.managed": "true", "dev.serve.project": p.ProjectID}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	user := fmt.Sprintf("%d:%d", opts.UID, opts.GID)
	return []plan.ServicePlan{nodeService(opts, p, labels, user, false)}
}

func validatePlan(p *plan.RuntimePlan) error {
	if p.ProjectID == "" || p.Root == "" {
		return fmt.Errorf("runtime plan is missing a project identity")
	}
	if p.Database.Driver != "" && p.Database.Driver != "sqlite" && p.Database.Driver != "none" {
		if p.Database.Password == "" {
			return fmt.Errorf("managed database %s has no generated password", p.Database.Driver)
		}
	}
	for _, svc := range p.Services {
		if svc.ID == "" {
			return fmt.Errorf("service with empty ID in plan")
		}
	}
	return nil
}

func resolvePHP(cfg config.Project, global config.Global, constraints []composer.Constraint) (string, error) {
	supported := SupportedPHPMinors()
	explicit := cfg.PHP.Version
	if explicit == "" {
		explicit = global.PHP.Version
	}
	if explicit != "" {
		minor := normalizeMinor(explicit)
		if _, err := PHPImage(minor); err != nil {
			return "", fmt.Errorf("php.version %q: %w", explicit, err)
		}
		for _, c := range constraints {
			if !c.Match(minor + ".0") {
				return "", fmt.Errorf("php.version %q does not satisfy Composer constraint %s", explicit, c.String())
			}
		}
		return minor, nil
	}
	if len(constraints) == 0 {
		return supported[0], nil
	}
	minor, err := composer.ResolvePHP(supported, constraints)
	if err != nil {
		return "", fmt.Errorf("%w; set php.version in serve.yaml to choose explicitly", err)
	}
	return minor, nil
}

func normalizeMinor(v string) string {
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return v
}

func planDatabase(opts Options) (plan.DatabasePlan, error) {
	req := opts.Requirements.Database
	driver := config.NormalizeDatabaseDriver(opts.Config.Services.Database.Driver)
	if driver == "" {
		driver = config.NormalizeDatabaseDriver(req.Driver)
	}
	if driver == "" {
		driver = "sqlite"
	}
	db := plan.DatabasePlan{Driver: driver, ExposePort: opts.Config.Services.Database.ExposePort, HostPort: opts.Config.Services.Database.Port}
	pgvector := opts.Config.Services.Database.Pgvector.Value(req.Pgvector)
	if pgvector && driver != "postgres" {
		if opts.Config.Services.Database.Pgvector == config.True {
			return db, fmt.Errorf("services.database.pgvector requires the postgres driver (driver is %q)", driver)
		}
		pgvector = false
	}
	switch driver {
	case "none":
		db.Driver = "none"
		return db, nil
	case "sqlite":
		path := req.Database
		if path == "" {
			path = filepath.Join("database", "database.sqlite")
		}
		if strings.HasPrefix(path, "/app/") {
			path = strings.TrimPrefix(path, "/app/")
		}
		if filepath.IsAbs(path) {
			rel, err := filepath.Rel(opts.Root, path)
			if err != nil || strings.HasPrefix(rel, "..") {
				return db, fmt.Errorf("SQLite database %q must live inside the project root", path)
			}
			path = rel
		}
		db.SQLitePath = filepath.Clean(path)
		db.Database = db.SQLitePath
		db.ServiceID = ""
		return db, nil
	}
	if req.Remote && !opts.AllowRemote && opts.Config.Services.Database.Driver == "" {
		return db, fmt.Errorf("project database host %q is not local; Serve will not silently redirect it (set services.database.driver or pass --allow-remote)", req.Host)
	}
	version := opts.Config.Services.Database.Version
	if version == "" {
		version = req.Version
	}
	if version == "" {
		version = DefaultDatabaseVersion(driver)
	}
	image, err := DatabaseImage(driver, version)
	if err != nil {
		return db, err
	}
	if pgvector {
		image, err = PgvectorImage(version)
		if err != nil {
			return db, err
		}
	}
	db.Version = version
	db.Database = opts.Config.Services.Database.Database
	if db.Database == "" {
		db.Database = databaseName(opts.Slug)
	}
	db.User = "serve"
	db.Volume = opts.ProjectID + "_db-data"
	db.Port = DatabasePort(driver)
	db.ServiceID = "db"
	db.Image = image
	db.Pgvector = pgvector
	if opts.Secrets != nil {
		password, err := opts.Secrets.GetOrCreate(opts.Paths, opts.ProjectID, "db-password")
		if err != nil {
			return db, err
		}
		db.Password = password
	}
	if db.Password == "" {
		return db, fmt.Errorf("cannot plan a managed %s database without a generated password", driver)
	}
	return db, nil
}

func planNode(opts Options) (plan.NodePlan, error) {
	det := opts.Requirements.Node
	dir := det.Directory
	if opts.Config.Node.Directory != "" {
		located, err := node.Locate(opts.Root, opts.Config.Node.Directory)
		if err != nil {
			return plan.NodePlan{}, err
		}
		dir = located
	}
	nodeRoot := opts.Root
	if dir != "" {
		nodeRoot = filepath.Join(opts.Root, dir)
	}

	reDetected, err := node.Detect(nodeRoot, readPackageJSON(nodeRoot), opts.Config.Node.Version, opts.Config.Node.PackageManager)
	if err != nil {
		return plan.NodePlan{}, err
	}
	if det.Present {
		reDetected.Present = true
	}
	det = reDetected
	det.Directory = dir
	if opts.Config.Node.Enabled == config.False {
		return plan.NodePlan{Enabled: false}, nil
	}

	script := opts.Config.Node.Script
	if script != "" {
		if _, ok := det.Scripts[script]; !ok {
			return plan.NodePlan{}, fmt.Errorf("node.script %q is not defined in package.json scripts", script)
		}
		det.Script = script
		det.HasScript = true
		if opts.Config.Node.DevServer == "" || opts.Config.Node.DevServer == "auto" {
			det.DevServer = node.DevServerForScript(det.Scripts[script])
			if det.DevServer == node.DevServerVite {
				det.HasVite = true
			}
		}
	}

	switch opts.Config.Node.DevServer {
	case "", "auto":
		// At the project root of a Laravel project, non-Vite dev scripts keep
		// their background-only behavior unless node.dev_server: node is
		// explicit. Node projects always plan their dev script.
		if dir == "" && det.DevServer == node.DevServerNode && opts.Requirements.Framework == "laravel" {
			det.DevServer = ""
		}
	case node.DevServerVite:
		if !det.HasVite {
			return plan.NodePlan{}, fmt.Errorf("node.dev_server is vite but the vite package was not detected in %s", displayNodeDirectory(dir))
		}
		det.DevServer = node.DevServerVite
	case node.DevServerNode:
		if !det.HasScript {
			return plan.NodePlan{}, fmt.Errorf("node.dev_server is node but package.json has no dev script in %s", displayNodeDirectory(dir))
		}
		det.DevServer = node.DevServerNode
	}

	enabled := opts.Config.Node.Enabled.Value(det.Present && (det.HasScript || det.DevServer != ""))
	if !enabled {
		return plan.NodePlan{Enabled: false}, nil
	}
	if !det.Present {
		return plan.NodePlan{}, fmt.Errorf("node is enabled but package.json is missing")
	}
	if det.DevServer == "" && !det.HasScript {
		return plan.NodePlan{}, fmt.Errorf("node is enabled but package.json has no dev script; add one or set node.enabled: false")
	}
	if det.DevServer == node.DevServerNode && !det.HasScript {
		return plan.NodePlan{}, fmt.Errorf("node.dev_server is node but package.json has no dev script")
	}
	if det.PackageManager == "bun" {
		return plan.NodePlan{}, fmt.Errorf("bun is not supported by Serve v1; use npm, pnpm or yarn")
	}
	if err := node.ValidateMajor(det.Version); err != nil {
		return plan.NodePlan{}, err
	}
	port := opts.Config.Node.Port
	if port == 0 {
		port = node.DefaultDevPort(det.DevServer)
	}
	name := det.Framework
	if name == "" {
		name = det.DevServer
	}
	domain := ""
	if det.DevServer != "" {
		domain = serviceDomain(opts.Domain, name)
	}
	return plan.NodePlan{
		Enabled:        true,
		Version:        det.Version,
		PackageManager: det.PackageManager,
		Script:         det.Script,
		Directory:      det.Directory,
		Framework:      det.Framework,
		DevServer:      det.DevServer,
		Port:           port,
		Name:           name,
		Domain:         domain,
		ViteConfig:     det.ViteConfig,
		Lockfile:       node.Lockfile(nodeRoot, det.PackageManager),
	}, nil
}

func readPackageJSON(root string) []byte {
	b, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nil
	}
	return b
}

func displayNodeDirectory(dir string) string {
	if dir == "" {
		return "the project root"
	}
	return filepath.ToSlash(dir)
}

func planQueue(opts Options) (plan.QueuePlan, error) {
	req := opts.Requirements.Queue
	enabled := opts.Config.Services.Queue.Enabled.Value(req.Async)
	if !enabled {
		return plan.QueuePlan{Enabled: false, Driver: req.Connection}, nil
	}
	if !req.Async {
		return plan.QueuePlan{}, fmt.Errorf("queue.enabled is true but QUEUE_CONNECTION=%q is synchronous; remove the override or change the connection", req.Connection)
	}
	workers := opts.Config.Services.Queue.Workers
	if workers <= 0 {
		workers = 1
	}
	command := req.Command
	if opts.Config.Services.Queue.Command != "" {
		command = opts.Config.Services.Queue.Command
	}
	if command == "" {
		command = "php artisan queue:listen --sleep=1 --tries=1"
	}
	parts, err := splitCommand(command)
	if err != nil {
		return plan.QueuePlan{}, fmt.Errorf("services.queue.command: %w", err)
	}
	return plan.QueuePlan{
		Enabled: true,
		Workers: workers,
		Command: parts,
		Horizon: req.Horizon && opts.Config.Services.Queue.Command == "",
		Driver:  req.Connection,
	}, nil
}

func splitCommand(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote")
	}
	flush()
	if len(out) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	return out, nil
}

func applyDatabaseEnv(env map[string]string, db plan.DatabasePlan, laravelVersion string) {
	switch db.Driver {
	case "none", "":
		return
	case "sqlite":
		env["DB_CONNECTION"] = "sqlite"
		env["DB_DATABASE"] = "/app/" + filepath.ToSlash(db.SQLitePath)
		env["DB_FOREIGN_KEYS"] = "true"
		env["DB_URL"] = "sqlite:////app/" + filepath.ToSlash(db.SQLitePath)
		env["DATABASE_URL"] = env["DB_URL"]
		return
	}
	connection := db.Driver
	if db.Driver == "postgres" {
		connection = "pgsql"
	}
	if db.Driver == "mariadb" {
		if major, _ := strconv.Atoi(laravelVersion); major > 0 && major < 11 {
			connection = "mysql"
		}
	}
	env["DB_CONNECTION"] = connection
	env["DB_HOST"] = "db"
	env["DB_PORT"] = strconv.Itoa(db.Port)
	env["DB_DATABASE"] = db.Database
	env["DB_USERNAME"] = db.User
	env["DB_PASSWORD"] = db.Password
	env["DB_SOCKET"] = ""
	scheme := "mysql"
	if db.Driver == "postgres" {
		scheme = "pgsql"
	}
	url := fmt.Sprintf("%s://%s:%s@db:%d/%s", scheme, db.User, db.Password, db.Port, db.Database)
	env["DB_URL"] = url
	env["DATABASE_URL"] = url
}

func applyRedisEnv(env map[string]string) {
	env["REDIS_HOST"] = "redis"
	env["REDIS_PORT"] = "6379"
	env["REDIS_PASSWORD"] = "null"
	if env["REDIS_CLIENT"] == "" {
		env["REDIS_CLIENT"] = "phpredis"
	}
	env["REDIS_URL"] = "redis://redis:6379/0"
}

func applyMailpitEnv(env map[string]string) {
	env["MAIL_MAILER"] = "smtp"
	env["MAIL_HOST"] = "mailpit"
	env["MAIL_PORT"] = "1025"
	env["MAIL_USERNAME"] = ""
	env["MAIL_PASSWORD"] = ""
	env["MAIL_ENCRYPTION"] = "null"
	env["MAIL_SCHEME"] = "null"
}

func applyFlociEnv(env map[string]string, bucket, publicDomain string) {
	env["AWS_ACCESS_KEY_ID"] = "test"
	env["AWS_SECRET_ACCESS_KEY"] = "test"
	env["AWS_DEFAULT_REGION"] = "us-east-1"
	env["AWS_BUCKET"] = bucket
	env["AWS_ENDPOINT"] = "http://floci:4566"
	env["AWS_ENDPOINT_URL"] = "http://floci:4566"
	env["AWS_USE_PATH_STYLE_ENDPOINT"] = "true"
	env["AWS_URL"] = "https://" + publicDomain
}

func applyAppEnv(env map[string]string, domain, slug string, nodePlan plan.NodePlan, cfg config.Project) {
	env["APP_URL"] = "https://" + domain
	env["SESSION_DOMAIN"] = "null"
	env["SESSION_COOKIE"] = "serve_" + strings.ReplaceAll(slug, "-", "_") + "_session"
	if _, ok := env["APP_ENV"]; !ok {
		env["APP_ENV"] = "local"
	}
	if _, ok := env["SANCTUM_STATEFUL_DOMAINS"]; ok {
		env["SANCTUM_STATEFUL_DOMAINS"] = domain
	}
	if nodePlan.DevServer == node.DevServerVite {
		env["VITE_APP_URL"] = "https://" + domain
	}
}

func copyMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+16)
	for k, v := range in {
		out[k] = v
	}
	return out
}

// serviceDomain nests a subservice under the project domain, for example
// mail.shop.localhost or nuxt.shop.localhost. Every project gets its own
// wildcard certificate SAN so the extra label stays inside *.shop.localhost.
func serviceDomain(base, service string) string {
	base = strings.TrimSpace(base)
	if base == "" || base == "localhost" {
		base = "serve.localhost"
	}
	if service == "" {
		return base
	}
	return service + "." + base
}

func databaseName(slug string) string {
	name := strings.ReplaceAll(strings.ToLower(slug), "-", "_")
	name = strings.Trim(name, "_")
	if name == "" {
		name = "serve"
	}
	if name[0] >= '0' && name[0] <= '9' {
		name = "db_" + name
	}
	if len(name) > 48 {
		name = name[:48]
	}
	return name
}

func sanitizeBucket(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '.':
			if !lastDash {
				b.WriteRune(r)
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-.")
	if len(out) < 3 {
		out = "serve-local"
	}
	if len(out) > 63 {
		out = strings.Trim(out[:63], "-.")
	}
	return out
}

func SortDiagnostics(d []plan.Diagnostic) {
	sort.SliceStable(d, func(i, j int) bool {
		if d[i].Level != d[j].Level {
			return d[i].Level < d[j].Level
		}
		return d[i].Code < d[j].Code
	})
}
