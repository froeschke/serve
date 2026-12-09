package laravel

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/froeschke/serve/internal/composer"
	"github.com/froeschke/serve/internal/env"
	"github.com/froeschke/serve/internal/framework"
	"github.com/froeschke/serve/internal/node"
	"github.com/froeschke/serve/internal/plan"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) ID() string { return "laravel" }

func (a *Adapter) Detect(ctx context.Context, root string) (bool, error) {
	if _, err := os.Stat(filepath.Join(root, "artisan")); err != nil {
		return false, nil
	}
	data, err := os.ReadFile(filepath.Join(root, "composer.json"))
	if err != nil {
		return false, nil
	}
	m, err := composer.ParseManifest(data)
	if err != nil {
		return false, fmt.Errorf("parse composer.json: %w", err)
	}
	return composer.FrameworkPackage(m) == "laravel/framework", nil
}

var versionPrefix = regexp.MustCompile(`^v?([0-9]+)`)

func (a *Adapter) Inspect(ctx context.Context, root string, files framework.ProjectFiles) (framework.Requirements, error) {
	req := framework.Requirements{Framework: "laravel", Scheduler: true}
	if files.ComposerJSON == nil {
		return req, fmt.Errorf("composer.json is missing")
	}
	m, err := composer.ParseManifest(files.ComposerJSON)
	if err != nil {
		return req, err
	}
	if composer.FrameworkPackage(m) != "laravel/framework" {
		return req, fmt.Errorf("composer.json does not require laravel/framework")
	}
	var lock *composer.Lock
	if files.ComposerLock != nil {
		lock, err = composer.ParseLock(files.ComposerLock)
		if err != nil {
			return req, err
		}
	}
	if lock == nil {
		req.Diagnostics = append(req.Diagnostics, plan.Diagnostic{
			Level:   plan.LevelInfo,
			Code:    "composer-lock-missing",
			Message: "composer.lock is missing; dependency installation may resolve newer versions",
			Fix:     "commit composer.lock for reproducible environments",
		})
	}

	req.LaravelVersion = laravelVersion(m, lock)
	req.PHPConstraints, err = composer.PHPConstraints(m, lock)
	if err != nil {
		return req, err
	}
	if len(req.PHPConstraints) == 0 {
		req.Diagnostics = append(req.Diagnostics, plan.Diagnostic{
			Level:   plan.LevelInfo,
			Code:    "php-version-default",
			Message: "no PHP constraint found in Composer metadata; Serve's default PHP minor will be used",
		})
	}
	req.PHPExtensions = composer.Extensions(m, lock)
	nodeRoot := root
	if files.NodeDirectory != "" {
		nodeRoot = filepath.Join(root, files.NodeDirectory)
	}
	req.Node, err = node.Detect(nodeRoot, files.PackageJSON, "", "")
	if err != nil {
		return req, err
	}
	req.Node.Directory = files.NodeDirectory
	req.AppKeyPresent = strings.TrimSpace(files.Env["APP_KEY"]) != ""
	if _, err := os.Stat(filepath.Join(root, "public", "storage")); err == nil {
		req.StorageLink = true
	}

	req.Database = detectDatabase(files, req.LaravelVersion)
	req.Database.Pgvector = composer.HasPackage(m, lock, "pgvector/pgvector")
	req.Redis = detectRedis(files.Env)
	req.Queue = detectQueue(files, m, lock, req.LaravelVersion)
	var s3Diags []plan.Diagnostic
	req.S3, s3Diags = detectS3(files.Env)
	req.Diagnostics = append(req.Diagnostics, s3Diags...)
	if req.Database.Remote {
		req.Diagnostics = append(req.Diagnostics, plan.Diagnostic{
			Level:   plan.LevelWarn,
			Code:    "remote-database",
			Message: fmt.Sprintf("the project points at a non-local database (%s); Serve will not silently redirect it", req.Database.Host),
			Fix:     "set services.database.driver explicitly, or pass --allow-remote to keep using it",
		})
	}
	if req.Queue.Connection == "" {
		req.Queue.Connection = "sync"
	}
	if req.Queue.Async && req.Queue.Connection != "sync" {
		req.Queue.Command = "php artisan queue:listen --sleep=1 --tries=1"
	}
	if req.Queue.Horizon && req.Queue.Async {
		req.Queue.Command = "php artisan horizon"
	}
	return req, nil
}

func (a *Adapter) Prepare(ctx context.Context, p *plan.RuntimePlan) error {
	root := p.Root
	example := filepath.Join(root, ".env.example")
	target := filepath.Join(root, ".env")
	if _, err := os.Stat(target); os.IsNotExist(err) {
		if _, statErr := os.Stat(example); statErr == nil {
			if _, err := env.CopyIfAbsent(example, target); err != nil {
				return fmt.Errorf("create .env from .env.example: %w", err)
			}
		}
	}
	return nil
}

func laravelVersion(m *composer.Manifest, lock *composer.Lock) string {
	if lock != nil {
		for _, p := range lock.Packages {
			if p.Name == "laravel/framework" {
				if match := versionPrefix.FindStringSubmatch(p.Version); len(match) > 1 {
					return match[1]
				}
			}
		}
	}
	if c, ok := m.Require["laravel/framework"]; ok {
		if match := versionPrefix.FindStringSubmatch(strings.TrimLeft(c, "^~>=< ")); len(match) > 1 {
			return match[1]
		}
	}
	return ""
}

func detectDatabase(files framework.ProjectFiles, laravelVersion string) framework.DatabaseRequirement {
	values := files.Env
	if !files.EnvExists && files.EnvExampleExists {
		values = files.EnvExample
	}
	req := framework.DatabaseRequirement{}
	rawURL := firstNonEmpty(values["DB_URL"], values["DATABASE_URL"])
	driver := strings.ToLower(strings.TrimSpace(values["DB_CONNECTION"]))
	if rawURL != "" {
		req.URL = rawURL
		if u, err := url.Parse(rawURL); err == nil {
			req.Host = u.Hostname()
			switch strings.ToLower(u.Scheme) {
			case "mysql", "mariadb":
				if driver == "" {
					driver = "mysql"
				}
			case "pgsql", "postgres", "postgresql":
				if driver == "" {
					driver = "pgsql"
				}
			case "sqlite":
				if driver == "" {
					driver = "sqlite"
				}
				if req.Database == "" {
					req.Database = u.Path
				}
			}
			if db := strings.TrimPrefix(u.Path, "/"); db != "" {
				req.Database = db
			}
			if u.User != nil && u.User.Username() != "" {
				req.Source = "DB_URL"
			}
		}
		req.Explicit = true
		req.Source = "DB_URL"
	}
	if driver == "" {
		driver = "sqlite"
		if major, _ := strconv.Atoi(laravelVersion); major > 0 && major < 11 {
			driver = "mysql"
		}
		req.Source = "Laravel default"
	} else if req.Source == "" {
		req.Source = "DB_CONNECTION"
		req.Explicit = true
	}
	req.Driver = driver
	if req.Database == "" {
		req.Database = values["DB_DATABASE"]
	}
	if req.Database == "" && driver == "sqlite" {
		req.Database = filepath.Join("database", "database.sqlite")
	}
	if req.Host == "" {
		req.Host = values["DB_HOST"]
	}
	if req.Host != "" && !isLocalHost(req.Host) {
		req.Remote = true
	}
	if driver == "sqlite" {
		req.Remote = false
	}
	return req
}

func detectRedis(values map[string]string) framework.RedisRequirement {
	var reasons []string
	keys := []string{"QUEUE_CONNECTION", "CACHE_STORE", "CACHE_DRIVER", "SESSION_DRIVER", "BROADCAST_CONNECTION"}
	for _, key := range keys {
		if strings.EqualFold(strings.TrimSpace(values[key]), "redis") {
			reasons = append(reasons, key+"=redis")
		}
	}
	if strings.TrimSpace(values["REDIS_URL"]) != "" {
		reasons = append(reasons, "REDIS_URL is set")
	}
	return framework.RedisRequirement{Used: len(reasons) > 0, Reasons: reasons}
}

func detectQueue(files framework.ProjectFiles, m *composer.Manifest, lock *composer.Lock, laravelVersion string) framework.QueueRequirement {
	conn := strings.ToLower(strings.TrimSpace(files.Env["QUEUE_CONNECTION"]))
	source := ".env QUEUE_CONNECTION"
	if conn == "" {
		source = "Laravel default"
		conn = "sync"
		if major, _ := strconv.Atoi(laravelVersion); major >= 11 || major == 0 {
			conn = "database"
		}
	}
	async := false
	switch conn {
	case "sync", "null", "":
		async = false
	default:
		async = true
	}
	horizon := composer.HasPackage(m, lock, "laravel/horizon") && conn == "redis"
	return framework.QueueRequirement{Connection: conn, Async: async, Horizon: horizon, Source: source}
}

func detectS3(values map[string]string) (bool, []plan.Diagnostic) {
	disk := strings.ToLower(firstNonEmpty(values["FILESYSTEM_DISK"], values["FILESYSTEM_DRIVER"]))
	endpoint := strings.ToLower(values["AWS_ENDPOINT"])
	localEndpoint := endpoint == "" || strings.Contains(endpoint, "localhost") || strings.Contains(endpoint, "floci") || strings.Contains(endpoint, "127.0.0.1") || strings.Contains(endpoint, ":4566")
	if disk == "s3" {
		if endpoint != "" && !localEndpoint {
			return false, []plan.Diagnostic{{
				Level:   plan.LevelWarn,
				Code:    "remote-s3",
				Message: "FILESYSTEM_DISK=s3 with a non-local AWS endpoint was detected; Serve will not redirect live S3 traffic",
				Fix:     "enable services.floci explicitly to use the local S3 emulator",
			}}
		}
		return true, nil
	}
	if values["AWS_BUCKET"] != "" && localEndpoint {
		return true, nil
	}
	return false, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func isLocalHost(host string) bool {
	switch strings.ToLower(host) {
	case "", "localhost", "127.0.0.1", "::1", "host.docker.internal", "db", "database", "mysql", "mariadb", "postgres", "pgsql", "redis", "mailpit":
		return true
	}
	return false
}
