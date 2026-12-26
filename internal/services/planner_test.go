package services_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/froeschke/serve/internal/compose"
	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/framework"
	"github.com/froeschke/serve/internal/node"
	"github.com/froeschke/serve/internal/services"
	"github.com/froeschke/serve/internal/state"
)

func testOptions(t *testing.T) services.Options {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "artisan"), []byte("#!/usr/bin/env php\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths := state.Paths{
		ConfigDir: filepath.Join(root, ".serve", "config"),
		DataDir:   filepath.Join(root, ".serve", "data"),
		StateDir:  filepath.Join(root, ".serve", "state"),
	}
	secrets, err := state.LoadSecrets(paths, "serve-shop-abc123")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultProject()
	cfg.PHP.Version = "8.3"
	return services.Options{
		Root:        root,
		ProjectID:   "serve-shop-abc123",
		Slug:        "shop",
		Domain:      "shop.localhost",
		Primary:     true,
		Config:      cfg,
		Paths:       paths,
		Secrets:     secrets,
		UID:         501,
		GID:         20,
		BaseEnv:     map[string]string{"APP_KEY": "base64:test", "APP_ENV": "local"},
		AllowRemote: false,
		Requirements: framework.Requirements{
			Framework:      "laravel",
			LaravelVersion: "12",
			Database: framework.DatabaseRequirement{
				Driver:   "postgres",
				Database: "shop",
				Host:     "db",
				Explicit: true,
			},
			Redis:         framework.RedisRequirement{Used: true, Reasons: []string{"QUEUE_CONNECTION=redis"}},
			Queue:         framework.QueueRequirement{Connection: "redis", Async: true},
			Scheduler:     true,
			PHPExtensions: []string{"ext-redis"},
		},
	}
}

func testNodeProjectOptions(t *testing.T) services.Options {
	t.Helper()
	root := t.TempDir()
	pkg := `{"scripts":{"dev":"nuxt dev"},"dependencies":{"nuxt":"^4.2.2","vite":"^6.0.0"},"packageManager":"pnpm@10.4.1"}`
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths := state.Paths{
		ConfigDir: filepath.Join(root, ".serve", "config"),
		DataDir:   filepath.Join(root, ".serve", "data"),
		StateDir:  filepath.Join(root, ".serve", "state"),
	}
	return services.Options{
		Root:        root,
		ProjectID:   "serve-shop-frontend-abc123",
		Slug:        "shop-frontend",
		Domain:      "shop-frontend.localhost",
		Primary:     true,
		Config:      config.DefaultProject(),
		Paths:       paths,
		UID:         501,
		GID:         20,
		BaseEnv:     map[string]string{},
		AllowRemote: false,
		Requirements: framework.Requirements{
			Framework: "node",
			Node: node.Detection{
				Present:        true,
				Script:         "dev",
				HasScript:      true,
				DevServer:      node.DevServerNode,
				Framework:      "nuxt",
				PackageManager: "pnpm",
				Version:        "22",
				VersionSource:  "serve default",
			},
		},
	}
}

func TestBuildPlanManagedPostgres(t *testing.T) {
	opts := testOptions(t)
	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.PHP.Version != "8.3" {
		t.Fatalf("php version = %s", p.PHP.Version)
	}
	if p.Database.Driver != "postgres" || p.Database.Image == "" {
		t.Fatalf("database = %+v", p.Database)
	}
	if p.Database.Password == "" {
		t.Fatal("managed database must have a generated password")
	}
	for _, id := range []string{"php", "web", "db", "redis", "mailpit", "scheduler"} {
		if !p.HasService(id) {
			t.Errorf("missing service %s", id)
		}
	}
	if got := p.Environment["DB_HOST"]; got != "db" {
		t.Errorf("DB_HOST = %q", got)
	}
	if got := p.Environment["APP_URL"]; got != "https://shop.localhost" {
		t.Errorf("APP_URL = %q", got)
	}
	if got := p.Environment["MAIL_HOST"]; got != "mailpit" {
		t.Errorf("MAIL_HOST = %q", got)
	}
	if got := p.Environment["REDIS_HOST"]; got != "redis" {
		t.Errorf("REDIS_HOST = %q", got)
	}
	for _, ext := range []string{"pdo_pgsql", "pgsql", "redis"} {
		found := false
		for _, have := range p.PHP.Extensions {
			if have == ext {
				found = true
			}
		}
		if !found {
			t.Errorf("missing PHP extension %s in %v", ext, p.PHP.Extensions)
		}
	}
}

func TestBuildPlanPgvector(t *testing.T) {
	opts := testOptions(t)
	opts.Config.Services.Database.Pgvector = config.True
	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Database.Pgvector {
		t.Fatal("pgvector should be enabled")
	}
	if !strings.HasPrefix(p.Database.Image, "pgvector/pgvector:0.8.7-pg17-trixie") {
		t.Fatalf("database image = %q", p.Database.Image)
	}
	if p.Generated["pgvector-init"] == "" {
		t.Fatal("missing generated pgvector init script")
	}
	db := p.Service("db")
	if db == nil {
		t.Fatal("missing db service")
	}
	mounted := false
	for _, volume := range db.Volumes {
		if volume.Target == "/docker-entrypoint-initdb.d/10-pgvector.sql" && volume.Source == p.Generated["pgvector-init"] {
			mounted = true
		}
	}
	if !mounted {
		t.Fatalf("db volumes = %+v", db.Volumes)
	}
	data, err := compose.RenderProject(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "10-pgvector.sql") {
		t.Fatalf("rendered compose is missing the pgvector init mount:\n%s", data)
	}
}

func TestBuildPlanDetectsPgvector(t *testing.T) {
	opts := testOptions(t)
	opts.Requirements.Database.Pgvector = true
	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Database.Pgvector {
		t.Fatal("detected pgvector should enable the extension")
	}
}

func TestBuildPlanRejectsPgvectorWithoutPostgres(t *testing.T) {
	opts := testOptions(t)
	opts.Requirements.Database = framework.DatabaseRequirement{Driver: "sqlite", Database: "database/database.sqlite"}
	opts.Config.Services.Database.Pgvector = config.True
	if _, err := services.BuildPlan(opts); err == nil {
		t.Fatal("expected pgvector to require the postgres driver")
	}
}

func TestBuildPlanSQLiteAndQueue(t *testing.T) {
	opts := testOptions(t)
	opts.Requirements.Database = framework.DatabaseRequirement{Driver: "sqlite", Database: "database/database.sqlite"}
	opts.Requirements.Redis = framework.RedisRequirement{}
	opts.Requirements.Queue = framework.QueueRequirement{Connection: "database", Async: true}
	opts.Config.Services.Redis.Enabled = config.False
	opts.Config.Services.Mailpit.Enabled = config.False
	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Database.Driver != "sqlite" {
		t.Fatalf("database = %+v", p.Database)
	}
	if p.HasService("db") {
		t.Fatal("SQLite should not plan a database container")
	}
	if !p.Queue.Enabled {
		t.Fatal("queue should be enabled")
	}
	if !p.HasService("queue") {
		t.Fatal("missing queue worker")
	}
	queue := p.Service("queue")
	if queue.Healthcheck == nil || !queue.Healthcheck.Disable {
		t.Fatalf("queue worker must disable the inherited php-fpm healthcheck: %+v", queue.Healthcheck)
	}
	if !p.HasService("scheduler") {
		t.Fatal("missing scheduler")
	}
	scheduler := p.Service("scheduler")
	if scheduler.Healthcheck == nil || !scheduler.Healthcheck.Disable {
		t.Fatalf("scheduler must disable the inherited php-fpm healthcheck: %+v", scheduler.Healthcheck)
	}
	if p.Environment["DB_DATABASE"] != "/app/database/database.sqlite" {
		t.Fatalf("DB_DATABASE = %q", p.Environment["DB_DATABASE"])
	}
}

func TestBuildPlanNestedFrontend(t *testing.T) {
	opts := testOptions(t)
	frontendDir := filepath.Join(opts.Root, "frontend")
	if err := os.MkdirAll(frontendDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := `{"scripts":{"dev":"next dev"},"dependencies":{"next":"^16.0.0"},"packageManager":"pnpm@10.0.0"}`
	if err := os.WriteFile(filepath.Join(frontendDir, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(frontendDir, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Config.Node.Directory = "frontend"

	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Node.Enabled || p.Node.Directory != "frontend" || p.Node.DevServer != "node" {
		t.Fatalf("node plan = %+v", p.Node)
	}
	if p.Node.PackageManager != "pnpm" {
		t.Fatalf("package manager = %q", p.Node.PackageManager)
	}
	if p.Node.Port != 3000 || p.Node.Domain != "next.shop.localhost" {
		t.Fatalf("node port/domain = %d/%s", p.Node.Port, p.Node.Domain)
	}
	if got := p.URLs["next"]; got != "https://next.shop.localhost" {
		t.Fatalf("node URL = %q", got)
	}
	if _, ok := p.URLs["vite"]; ok {
		t.Fatal("a standalone frontend should not expose a Vite URL")
	}
	nodeSvc := p.Service("node")
	if nodeSvc == nil {
		t.Fatal("missing node service")
	}
	if nodeSvc.WorkingDir != "/app/frontend" {
		t.Errorf("working dir = %q", nodeSvc.WorkingDir)
	}
	if nodeSvc.Proxy == nil || nodeSvc.Proxy.Domain != "next.shop.localhost" || nodeSvc.Proxy.Port != 3000 {
		t.Errorf("proxy = %+v", nodeSvc.Proxy)
	}
	if nodeSvc.Environment["PORT"] != "3000" || nodeSvc.Environment["HOST"] != "0.0.0.0" {
		t.Errorf("node environment = %v", nodeSvc.Environment)
	}
	data, err := compose.RenderProject(p)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"working_dir: /app/frontend", "Host(`next.shop.localhost`)"} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered compose is missing %q", want)
		}
	}
}

func TestBuildPlanUsesFrameworkSubdomain(t *testing.T) {
	opts := testOptions(t)
	nuxtDir := filepath.Join(opts.Root, "nuxt")
	if err := os.MkdirAll(nuxtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := `{"scripts":{"dev":"nuxt dev"},"dependencies":{"nuxt":"^3.0.0","vite":"^6.0.0"}}`
	if err := os.WriteFile(filepath.Join(nuxtDir, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Config.Node.Directory = "nuxt"

	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Node.Framework != "nuxt" || p.Node.Domain != "nuxt.shop.localhost" {
		t.Fatalf("node plan = %+v", p.Node)
	}
	if got := p.URLs["nuxt"]; got != "https://nuxt.shop.localhost" {
		t.Fatalf("nuxt URL = %q", got)
	}
	if p.Mailpit.Domain != "mail.shop.localhost" {
		t.Fatalf("mailpit domain = %q", p.Mailpit.Domain)
	}
	if got := p.URLs["mail"]; got != "https://mail.shop.localhost" {
		t.Fatalf("mail URL = %q", got)
	}
}

func TestBuildPlanNodeProject(t *testing.T) {
	opts := testNodeProjectOptions(t)
	if err := os.WriteFile(filepath.Join(opts.Root, ".env.example"), []byte("API_URL=http://localhost:3000/api\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Config.Env = map[string]string{"API_URL": "https://shop.localhost/api"}
	opts.BaseEnv = map[string]string{"API_URL": "http://localhost:3000/api"}

	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Framework != "node" {
		t.Fatalf("framework = %q", p.Framework)
	}
	if len(p.Services) != 1 || p.Service("node") == nil {
		t.Fatalf("services = %+v", p.Services)
	}
	if p.HasService("php") || p.HasService("web") || p.HasService("db") {
		t.Fatal("a node project must not plan PHP-side services")
	}
	if p.Mailpit.Enabled || p.Redis.Enabled || p.Queue.Enabled || p.Scheduler.Enabled || p.Floci.Enabled {
		t.Fatal("node projects run no managed services by default")
	}
	if p.Node.Domain != "shop-frontend.localhost" {
		t.Fatalf("node domain = %q", p.Node.Domain)
	}
	if got := p.URLs["app"]; got != "https://shop-frontend.localhost" {
		t.Fatalf("app URL = %q", got)
	}
	if got := p.Environment["API_URL"]; got != "https://shop.localhost/api" {
		t.Fatalf("serve.yaml env must override the base .env value, got %q", got)
	}

	nodeSvc := p.Service("node")
	if nodeSvc.WorkingDir != "/app" {
		t.Errorf("working dir = %q", nodeSvc.WorkingDir)
	}
	if len(nodeSvc.DependsOn) != 0 {
		t.Errorf("node service must not depend on web: %v", nodeSvc.DependsOn)
	}
	if nodeSvc.Proxy == nil || nodeSvc.Proxy.Domain != "shop-frontend.localhost" || nodeSvc.Proxy.Port != 3000 {
		t.Errorf("proxy = %+v", nodeSvc.Proxy)
	}
	if nodeSvc.Environment["PORT"] != "3000" || nodeSvc.Environment["HOST"] != "0.0.0.0" {
		t.Errorf("node environment = %v", nodeSvc.Environment)
	}
	if _, ok := p.Generated["php-dockerfile"]; ok {
		t.Error("node projects generate no PHP Dockerfile")
	}

	data, err := compose.RenderProject(p)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"Host(`shop-frontend.localhost`)", "corepack pnpm run dev"} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered compose is missing %q", want)
		}
	}
	for _, unwanted := range []string{"serversideup/php", "php-ini"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("rendered compose must not contain %q", unwanted)
		}
	}
}

func TestBuildPlanNodeProjectRejectsLaravelOverrides(t *testing.T) {
	cases := []struct {
		name string
		mut  func(opts *services.Options)
		want string
	}{
		{"php version", func(o *services.Options) { o.Config.PHP.Version = "8.3" }, "apply to Laravel projects only"},
		{"php extensions", func(o *services.Options) { o.Config.PHP.Extensions = []string{"imagick"} }, "apply to Laravel projects only"},
		{"database driver", func(o *services.Options) { o.Config.Services.Database.Driver = "postgres" }, "services.database"},
		{"redis", func(o *services.Options) { o.Config.Services.Redis.Enabled = config.True }, "services.redis.enabled"},
		{"mailpit", func(o *services.Options) { o.Config.Services.Mailpit.Enabled = config.True }, "services.mailpit.enabled"},
		{"vite dev server", func(o *services.Options) { o.Config.Node.DevServer = "vite" }, "Laravel's Vite integration"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := testNodeProjectOptions(t)
			tc.mut(&opts)
			_, err := services.BuildPlan(opts)
			if err == nil {
				t.Fatalf("expected an error mentioning %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestBuildPlanNodeProjectNeedsDevServer(t *testing.T) {
	opts := testNodeProjectOptions(t)
	if err := os.Remove(filepath.Join(opts.Root, "package.json")); err != nil {
		t.Fatal(err)
	}
	opts.Requirements.Node = node.Detection{}

	_, err := services.BuildPlan(opts)
	if err == nil {
		t.Fatal("expected an error for a node project without a dev server")
	}
	if !strings.Contains(err.Error(), "dev script") {
		t.Fatalf("error = %v", err)
	}
}

func TestBuildPlanExplicitRootDevServer(t *testing.T) {
	opts := testOptions(t)
	pkg := `{"scripts":{"dev":"next dev"},"dependencies":{"next":"^16.0.0"}}`
	if err := os.WriteFile(filepath.Join(opts.Root, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Config.Node.DevServer = "node"

	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Node.DevServer != "node" || p.Node.Domain != "next.shop.localhost" {
		t.Fatalf("node plan = %+v", p.Node)
	}
	if got := p.URLs["next"]; got != "https://next.shop.localhost" {
		t.Fatalf("node URL = %q", got)
	}
}

func TestBuildPlanViteWrapperMountsOutsideNodeModules(t *testing.T) {
	opts := testOptions(t)
	pkg := `{"scripts":{"dev":"vite"},"devDependencies":{"vite":"^7.0.0"}}`
	if err := os.WriteFile(filepath.Join(opts.Root, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(opts.Root, "package-lock.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Node.DevServer != "vite" {
		t.Fatalf("dev server = %q", p.Node.DevServer)
	}
	svc := p.Service("node")
	if svc == nil {
		t.Fatal("missing node service")
	}

	// npm ci empties node_modules, so the wrapper must not be a bind mount
	// inside it: unlinking a bind-mounted file fails with EBUSY.
	wrapperMounted := false
	for _, v := range svc.Volumes {
		if strings.Contains(v.Target, "/node_modules/") {
			t.Errorf("volume must not target node_modules: %s", v.Target)
		}
		if v.Target == "/opt/serve/vite-server.mjs" {
			wrapperMounted = v.ReadOnly && v.Source == p.Generated["vite-wrapper"]
		}
	}
	if !wrapperMounted {
		t.Fatal("missing read-only wrapper mount at /opt/serve/vite-server.mjs")
	}

	command := strings.Join(svc.Command, " ")
	for _, want := range []string{
		"npm ci",
		"mkdir -p /app/node_modules/.serve",
		"cp /opt/serve/vite-server.mjs /app/node_modules/.serve/vite-server.mjs",
		"exec node /app/node_modules/.serve/vite-server.mjs",
	} {
		if !strings.Contains(command, want) {
			t.Errorf("command is missing %q: %s", want, command)
		}
	}
	if strings.Index(command, "npm ci") > strings.Index(command, "cp /opt/serve/vite-server.mjs") {
		t.Error("the wrapper must be copied after the install step")
	}
	// Traefik removes routes for unhealthy containers, so the probe must not
	// depend on an HTTP path (Vite answers / with 404 in a Laravel app).
	if svc.Healthcheck == nil {
		t.Fatal("missing vite healthcheck")
	}
	test := strings.Join(svc.Healthcheck.Test, " ")
	if strings.Contains(test, "http://") || !strings.Contains(test, "connect(5173") {
		t.Errorf("vite healthcheck must probe the TCP listener on 5173: %+v", svc.Healthcheck)
	}
}

func TestBuildPlanRootDevScriptWithoutProxy(t *testing.T) {
	opts := testOptions(t)
	pkg := `{"scripts":{"dev":"node server.js"}}`
	if err := os.WriteFile(filepath.Join(opts.Root, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Node.Enabled {
		t.Fatal("root dev script should still run")
	}
	if p.Node.DevServer != "" {
		t.Fatalf("root dev server should not be proxied without an explicit setting: %+v", p.Node)
	}
	if p.Service("node").Proxy != nil {
		t.Fatal("root dev script without dev_server should not publish a proxy route")
	}
}

func TestBuildPlanFlociUsesPathStyleRouting(t *testing.T) {
	opts := testOptions(t)
	opts.Requirements.S3 = true

	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	svc := p.Service("floci")
	if svc == nil {
		t.Fatal("missing Floci service")
	}
	router := opts.ProjectID + "-s3"
	pathStyle := router + "-path-style"
	for label, want := range map[string]string{
		"traefik.http.services." + router + ".loadbalancer.passhostheader":                         "false",
		"traefik.http.routers." + router + ".middlewares":                                          pathStyle,
		"traefik.http.middlewares." + pathStyle + ".headers.customrequestheaders.X-Forwarded-Host": "floci",
	} {
		if got := svc.Labels[label]; got != want {
			t.Errorf("%s = %q, want %q", label, got, want)
		}
	}
}

func TestRenderedComposeIsValidYAML(t *testing.T) {
	opts := testOptions(t)
	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	data, err := compose.RenderProject(p)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"php:", "web:", "db:", "serve-proxy", "Host(`shop.localhost`)"} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered compose is missing %q", want)
		}
	}
	redacted, err := compose.Redact(data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(redacted), p.Database.Password) {
		t.Fatal("redacted compose leaked the database password")
	}
}

func TestGenerateDockerfile(t *testing.T) {
	image, err := services.PHPImage("8.3")
	if err != nil {
		t.Fatal(err)
	}
	data, err := services.GenerateDockerfile(services.DockerfileOptions{
		BaseImage:  image,
		Extensions: []string{"bcmath", "pdo_pgsql", "redis", "memcached"},
		UID:        501,
		GID:        20,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"serversideup/php:8.3-fpm",
		"apt-get install -y --no-install-recommends git",
		"install-php-extensions",
		"docker-php-serversideup-set-id www-data 501:20",
		"USER www-data",
		"COPY --chmod=0644 php.ini",
	} {
		if !strings.Contains(data, want) {
			t.Errorf("Dockerfile missing %q:\n%s", want, data)
		}
	}
	if strings.Contains(data, "COPY --from=composer") {
		t.Errorf("ServerSideUp images already include Composer:\n%s", data)
	}
}

func TestBuildPlanRejectsRemoteDatabase(t *testing.T) {
	opts := testOptions(t)
	opts.Config.Services.Database.Driver = ""
	opts.Requirements.Database = framework.DatabaseRequirement{Driver: "mysql", Host: "db.example.com", Remote: true}
	if _, err := services.BuildPlan(opts); err == nil {
		t.Fatal("expected remote database protection error")
	}
	opts.AllowRemote = true
	if _, err := services.BuildPlan(opts); err != nil {
		t.Fatalf("allow-remote should permit the database: %v", err)
	}
}

func TestWorkspacePlanIsolatesEnvAndCanDisableBackgroundProcesses(t *testing.T) {
	opts := testOptions(t)
	opts.Primary = false
	opts.WorkspaceID = "payments"
	opts.Slug = "shop-payments"
	opts.Domain = "shop-payments.localhost"
	opts.Config.Workspace.BackgroundProcesses = config.False
	opts.BaseEnv["APP_URL"] = "https://shop.localhost"
	opts.BaseEnv["DB_DATABASE"] = "shop"
	opts.BaseEnv["SESSION_COOKIE"] = "primary_session"
	p, err := services.BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Queue.Enabled {
		t.Fatal("queue should be disabled by workspace.background_processes")
	}
	if p.Scheduler.Enabled {
		t.Fatal("scheduler should be disabled by workspace.background_processes")
	}
	if got := p.Environment["APP_URL"]; got != "https://shop-payments.localhost" {
		t.Errorf("APP_URL = %q", got)
	}
	if got := p.Environment["SESSION_COOKIE"]; got != "serve_shop_payments_session" {
		t.Errorf("SESSION_COOKIE = %q", got)
	}
	if got := p.Environment["DB_DATABASE"]; got == "shop" {
		t.Error("workspace database name inherited the primary database")
	}
}
