package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/froeschke/serve/internal/node"
	"github.com/froeschke/serve/internal/plan"
	"github.com/froeschke/serve/internal/toolconfig"
)

func buildServices(opts Options, p *plan.RuntimePlan) []plan.ServicePlan {
	id := p.ProjectID
	phpTag := id + "-php:local"
	labels := func(extra map[string]string) map[string]string {
		out := map[string]string{"dev.serve.managed": "true", "dev.serve.project": id}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	appEnv := func() map[string]string {
		env := copyMap(p.Environment)
		env["HOME"] = "/tmp"
		env["COMPOSER_HOME"] = "/tmp/composer"
		env["COMPOSER_ALLOW_SUPERUSER"] = "1"
		return env
	}
	user := fmt.Sprintf("%d:%d", opts.UID, opts.GID)
	appVolumes := []plan.VolumePlan{
		{Source: opts.Root, Target: "/app"},
		{Source: p.Generated["php-ini"], Target: "/usr/local/etc/php/conf.d/zz-serve.ini", ReadOnly: true},
		{Source: p.Generated["fpm-conf"], Target: "/usr/local/etc/php-fpm.d/zz-serve.conf", ReadOnly: true},
	}
	depends := []string{}
	if p.Database.ServiceID != "" {
		depends = append(depends, p.Database.ServiceID)
	}
	if p.Redis.Enabled {
		depends = append(depends, "redis")
	}
	if p.Mailpit.Enabled {
		depends = append(depends, "mailpit")
	}
	if p.Floci.Enabled {
		depends = append(depends, "floci")
	}

	php := plan.ServicePlan{
		ID:           "php",
		Kind:         "php",
		Image:        phpTag,
		Build:        true,
		BuildContext: p.PHP.BuildContext,
		Dockerfile:   p.PHP.Dockerfile,
		User:         user,
		WorkingDir:   "/app",
		Environment:  appEnv(),
		Volumes:      appVolumes,
		DependsOn:    append([]string(nil), depends...),
		Restart:      "unless-stopped",
		Networks:     []string{"default"},
		Healthcheck: &plan.Healthcheck{
			Test:     []string{"CMD-SHELL", "php -v >/dev/null 2>&1"},
			Interval: "5s", Timeout: "3s", Retries: 12, StartPeriod: "5s",
		},
		Labels: labels(nil),
	}
	services := []plan.ServicePlan{php}

	web := plan.ServicePlan{
		ID:          "web",
		Kind:        "web",
		Image:       NginxImage,
		Command:     nil,
		Environment: map[string]string{"TZ": "UTC"},
		Volumes: []plan.VolumePlan{
			{Source: opts.Root, Target: "/app", ReadOnly: true},
			{Source: p.Generated["nginx-conf"], Target: "/etc/nginx/conf.d/default.conf", ReadOnly: true},
		},
		DependsOn: []string{"php"},
		Restart:   "unless-stopped",
		Networks:  []string{"default", plan.ProxyNetwork},
		Proxy:     &plan.ProxyRoute{Domain: p.Domain, Port: 80},
		Healthcheck: &plan.Healthcheck{
			Test:     []string{"CMD-SHELL", "wget -q --spider http://127.0.0.1/nginx-health || exit 1"},
			Interval: "5s", Timeout: "3s", Retries: 12, StartPeriod: "3s",
		},
		Labels: labels(traefikLabels(id+"-app", p.Domain, 80)),
	}
	services = append(services, web)

	if p.Database.ServiceID == "db" {
		services = append(services, databaseService(opts, p, labels))
	}
	if p.Redis.Enabled {
		services = append(services, redisService(p, labels))
	}
	if p.Mailpit.Enabled {
		services = append(services, mailpitService(opts, p, labels))
	}
	if p.Floci.Enabled {
		services = append(services, flociService(p, labels))
		services = append(services, flociInitService(p, labels))
	}
	if p.Queue.Enabled {
		for i := 0; i < p.Queue.Workers; i++ {
			svcID := "queue"
			if i > 0 {
				svcID = fmt.Sprintf("queue-%d", i+1)
			}
			services = append(services, plan.ServicePlan{
				ID:          svcID,
				Kind:        "queue",
				Image:       phpTag,
				Command:     append([]string(nil), p.Queue.Command...),
				User:        user,
				WorkingDir:  "/app",
				Environment: appEnv(),
				Volumes:     []plan.VolumePlan{{Source: opts.Root, Target: "/app"}},
				DependsOn:   append([]string{"php"}, depends...),
				Restart:     "unless-stopped",
				StopGrace:   "30s",
				Networks:    []string{"default"},
				Labels:      labels(nil),
				// The PHP image inherits a php-fpm healthcheck from its base
				// image. Queue workers do not run php-fpm, so running that
				// check would always mark them unhealthy.
				Healthcheck: &plan.Healthcheck{Disable: true},
			})
		}
	}
	if p.Scheduler.Enabled {
		services = append(services, plan.ServicePlan{
			ID:          "scheduler",
			Kind:        "scheduler",
			Image:       phpTag,
			Command:     []string{"php", "artisan", "schedule:work"},
			User:        user,
			WorkingDir:  "/app",
			Environment: appEnv(),
			Volumes:     []plan.VolumePlan{{Source: opts.Root, Target: "/app"}},
			DependsOn:   append([]string{"php"}, depends...),
			Restart:     "unless-stopped",
			StopGrace:   "30s",
			Networks:    []string{"default"},
			Labels:      labels(nil),
			// Same as the queue worker: disable the inherited php-fpm
			// healthcheck that the PHP base image defines.
			Healthcheck: &plan.Healthcheck{Disable: true},
		})
	}
	if p.Node.Enabled {
		services = append(services, nodeService(opts, p, labels, user, true))
	}
	return services
}

func databaseService(opts Options, p *plan.RuntimePlan, labels func(map[string]string) map[string]string) plan.ServicePlan {
	db := p.Database
	env := map[string]string{"TZ": "UTC"}
	var target string
	var health *plan.Healthcheck
	switch db.Driver {
	case "postgres":
		env["POSTGRES_DB"] = db.Database
		env["POSTGRES_USER"] = db.User
		env["POSTGRES_PASSWORD"] = db.Password
		health = &plan.Healthcheck{
			Test:     []string{"CMD-SHELL", "pg_isready -U $$POSTGRES_USER -d $$POSTGRES_DB"},
			Interval: "5s", Timeout: "5s", Retries: 20, StartPeriod: "5s",
		}
		if strings.HasPrefix(db.Version, "18") {
			target = "/var/lib/postgresql"
		} else {
			target = "/var/lib/postgresql/data"
		}
	case "mysql":
		env["MYSQL_DATABASE"] = db.Database
		env["MYSQL_USER"] = db.User
		env["MYSQL_PASSWORD"] = db.Password
		env["MYSQL_ROOT_PASSWORD"] = db.Password
		target = "/var/lib/mysql"
		health = &plan.Healthcheck{
			Test:     []string{"CMD-SHELL", `mysqladmin ping -h 127.0.0.1 -u root -p"$$MYSQL_ROOT_PASSWORD" --silent`},
			Interval: "5s", Timeout: "5s", Retries: 30, StartPeriod: "10s",
		}
	case "mariadb":
		env["MARIADB_DATABASE"] = db.Database
		env["MARIADB_USER"] = db.User
		env["MARIADB_PASSWORD"] = db.Password
		env["MARIADB_ROOT_PASSWORD"] = db.Password
		target = "/var/lib/mysql"
		health = &plan.Healthcheck{
			Test:     []string{"CMD", "healthcheck.sh", "--connect", "--innodb_initialized"},
			Interval: "5s", Timeout: "5s", Retries: 30, StartPeriod: "10s",
		}
	}
	svc := plan.ServicePlan{
		ID:          "db",
		Kind:        "database",
		Image:       db.Image,
		Environment: env,
		Volumes: []plan.VolumePlan{
			{Key: "db-data", Name: db.Volume, Target: target},
		},
		Healthcheck: health,
		Restart:     "unless-stopped",
		Networks:    []string{"default"},
		Labels:      labels(nil),
	}
	if db.Pgvector {
		svc.Volumes = append(svc.Volumes, plan.VolumePlan{
			Source:   p.Generated["pgvector-init"],
			Target:   "/docker-entrypoint-initdb.d/10-pgvector.sql",
			ReadOnly: true,
		})
	}
	if db.ExposePort {
		hostPort := db.HostPort
		if hostPort == 0 {
			hostPort = db.Port
		}
		svc.Ports = []string{fmt.Sprintf("127.0.0.1:%d:%d", hostPort, db.Port)}
	}
	return svc
}

func redisService(p *plan.RuntimePlan, labels func(map[string]string) map[string]string) plan.ServicePlan {
	return plan.ServicePlan{
		ID:      "redis",
		Kind:    "redis",
		Image:   RedisImage,
		Command: []string{"redis-server", "--appendonly", "yes"},
		Volumes: []plan.VolumePlan{{Key: "redis-data", Name: p.Redis.Volume, Target: "/data"}},
		Healthcheck: &plan.Healthcheck{
			Test: []string{"CMD", "redis-cli", "ping"}, Interval: "5s", Timeout: "3s", Retries: 20,
		},
		Restart:  "unless-stopped",
		Networks: []string{"default"},
		Labels:   labels(nil),
	}
}

func mailpitService(opts Options, p *plan.RuntimePlan, labels func(map[string]string) map[string]string) plan.ServicePlan {
	return plan.ServicePlan{
		ID:    "mailpit",
		Kind:  "mailpit",
		Image: MailpitImage,
		Environment: map[string]string{
			"MP_DATABASE":                 "/data/mailpit.db",
			"MP_MAX_MESSAGES":             "500",
			"MP_SMTP_AUTH_ACCEPT_ANY":     "1",
			"MP_SMTP_AUTH_ALLOW_INSECURE": "1",
		},
		Volumes:  []plan.VolumePlan{{Key: "mailpit-data", Name: p.ProjectID + "_mailpit-data", Target: "/data"}},
		Restart:  "unless-stopped",
		Networks: []string{"default", plan.ProxyNetwork},
		Proxy:    &plan.ProxyRoute{Domain: p.Mailpit.Domain, Port: 8025},
		Labels:   labels(traefikLabels(p.ProjectID+"-mail", p.Mailpit.Domain, 8025)),
	}
}

func flociService(p *plan.RuntimePlan, labels func(map[string]string) map[string]string) plan.ServicePlan {
	router := p.ProjectID + "-s3"
	pathStyle := router + "-path-style"
	s3Labels := traefikLabels(router, p.Floci.Domain, 4566)
	s3Labels["traefik.http.services."+router+".loadbalancer.passhostheader"] = "false"
	s3Labels["traefik.http.routers."+router+".middlewares"] = pathStyle
	s3Labels["traefik.http.middlewares."+pathStyle+".headers.customrequestheaders.X-Forwarded-Host"] = "floci"

	return plan.ServicePlan{
		ID:    "floci",
		Kind:  "floci",
		Image: p.Floci.Image,
		Environment: map[string]string{
			"FLOCI_HOSTNAME":                 "floci",
			"FLOCI_STORAGE_MODE":             "persistent",
			"FLOCI_STORAGE_PERSISTENT_PATH":  "/data",
			"FLOCI_DEFAULT_REGION":           "us-east-1",
			"FLOCI_BASE_URL":                 "http://floci:4566",
			"FLOCI_SERVICES_UI_ENABLED":      "false",
			"FLOCI_SERVICES_S3_ENFORCE_AUTH": "false",
		},
		Volumes:  []plan.VolumePlan{{Key: "floci-data", Name: p.Floci.Volume, Target: "/data"}},
		Restart:  "unless-stopped",
		Networks: []string{"default", plan.ProxyNetwork},
		Proxy:    &plan.ProxyRoute{Domain: p.Floci.Domain, Port: 4566},
		Labels:   labels(s3Labels),
	}
}

func flociInitService(p *plan.RuntimePlan, labels func(map[string]string) map[string]string) plan.ServicePlan {
	script := `set -e
for i in $(seq 1 60); do
  if aws --endpoint-url http://floci:4566 s3api head-bucket --bucket "$$BUCKET" >/dev/null 2>&1; then exit 0; fi
  if aws --endpoint-url http://floci:4566 s3api create-bucket --bucket "$$BUCKET" >/dev/null 2>&1; then exit 0; fi
  sleep 1
done
echo "floci bucket bootstrap failed for $$BUCKET" >&2
exit 1`
	return plan.ServicePlan{
		ID:         "floci-init",
		Kind:       "floci-init",
		Image:      AWSCLIImage,
		Entrypoint: []string{"/bin/sh", "-c"},
		Command:    []string{script},
		Environment: map[string]string{
			"AWS_ACCESS_KEY_ID":     "test",
			"AWS_SECRET_ACCESS_KEY": "test",
			"AWS_DEFAULT_REGION":    "us-east-1",
			"BUCKET":                p.Floci.Bucket,
		},
		DependsOn: []string{"floci"},
		Restart:   "no",
		Networks:  []string{"default"},
		Labels:    labels(nil),
	}
}

func nodeService(opts Options, p *plan.RuntimePlan, labels func(map[string]string) map[string]string, user string, withWeb bool) plan.ServicePlan {
	image, _ := NodeImage(p.Node.Version)
	env := copyMap(p.Environment)
	env["HOME"] = "/tmp"
	env["NPM_CONFIG_UPDATE_NOTIFIER"] = "false"
	env["COREPACK_ENABLE_DOWNLOAD_PROMPT"] = "0"
	volumes := []plan.VolumePlan{{Source: opts.Root, Target: "/app"}}
	home, _ := os.UserHomeDir()
	nodeConfig := toolconfig.Node(home)
	for key, value := range nodeConfig.Env {
		env[key] = value
	}
	for _, mount := range nodeConfig.Mounts {
		volumes = append(volumes, plan.VolumePlan{Source: mount.Source, Target: mount.Target, ReadOnly: mount.ReadOnly})
	}
	nodeRoot := "/app"
	if p.Node.Directory != "" {
		nodeRoot = "/app/" + filepath.ToSlash(p.Node.Directory)
	}
	wrapperDir := nodeRoot + "/node_modules/.serve"
	wrapperPath := wrapperDir + "/vite-server.mjs"
	var run []string
	var prep []string
	switch p.Node.DevServer {
	case node.DevServerVite:
		run = []string{"node", wrapperPath}
		// npm ci removes node_modules before installing. A bind-mounted wrapper
		// file inside node_modules cannot be unlinked (EBUSY), so install first
		// and copy the wrapper in from its own mount afterwards.
		prep = []string{
			"mkdir -p " + shellQuote(wrapperDir),
			"cp " + shellQuote("/opt/serve/vite-server.mjs") + " " + shellQuote(wrapperPath),
		}
	case node.DevServerNode:
		run = node.RunCommand(p.Node.PackageManager, p.Node.Script)
		// Most Node dev servers read HOST/PORT when the script does not set a
		// bind address explicitly.
		env["HOST"] = "0.0.0.0"
		env["PORT"] = strconv.Itoa(p.Node.Port)
	default:
		run = node.RunCommand(p.Node.PackageManager, p.Node.Script)
	}
	install := node.InstallCommand(filepath.Join(opts.Root, p.Node.Directory), p.Node.PackageManager, p.Node.Lockfile)
	steps := []string{shellJoin(install)}
	steps = append(steps, prep...)
	steps = append(steps, "exec "+shellJoin(run))
	command := []string{"sh", "-lc", strings.Join(steps, " && ")}
	if p.Node.DevServer == node.DevServerVite {
		volumes = append(volumes, plan.VolumePlan{
			Source: p.Generated["vite-wrapper"], Target: "/opt/serve/vite-server.mjs", ReadOnly: true,
		})
		env["SERVE_APP_ROOT"] = nodeRoot
		env["SERVE_VITE_HOST"] = "0.0.0.0"
		env["SERVE_VITE_PORT"] = strconv.Itoa(p.Node.Port)
		env["SERVE_VITE_PUBLIC_HOST"] = p.Node.Domain
		env["SERVE_VITE_PUBLIC_PROTOCOL"] = "https"
		env["SERVE_VITE_PUBLIC_PORT"] = "443"
		env["SERVE_VITE_HOT_FILE"] = "/app/public/hot"
		if p.Node.ViteConfig != "" {
			env["SERVE_VITE_CONFIG"] = nodeRoot + "/" + filepath.ToSlash(p.Node.ViteConfig)
		}
	}
	svc := plan.ServicePlan{
		ID:          "node",
		Kind:        "node",
		Image:       image,
		Command:     command,
		User:        user,
		WorkingDir:  nodeRoot,
		Environment: env,
		Volumes:     volumes,
		Restart:     "unless-stopped",
		StopGrace:   "10s",
		Networks:    []string{"default", plan.ProxyNetwork},
		Labels:      labels(nil),
	}
	// The Laravel stack starts the dev server only alongside nginx, so order
	// it after web. A standalone node project has no web service.
	if p.Node.DevServer == node.DevServerNode && withWeb {
		svc.DependsOn = []string{"web"}
	}
	if p.Node.DevServer != "" {
		svc.Proxy = &plan.ProxyRoute{Domain: p.Node.Domain, Port: p.Node.Port, Websocket: true}
		svc.Labels = labels(traefikLabels(p.ProjectID+"-"+p.Node.DevServer, p.Node.Domain, p.Node.Port))
		// Traefik removes Docker routes for unhealthy containers. Probe the TCP
		// listener rather than an HTTP path: dev servers may answer / with a
		// redirect or 404, and an HTTP failure would silently unpublish the route
		// even though the container is serving.
		probe := fmt.Sprintf(`node -e "const s=require('net').connect(%d,'127.0.0.1');s.setTimeout(2000,()=>process.exit(1));s.on('connect',()=>{s.end();process.exit(0)});s.on('error',()=>process.exit(1))"`, p.Node.Port)
		svc.Healthcheck = &plan.Healthcheck{
			Test:     []string{"CMD-SHELL", probe},
			Interval: "5s", Timeout: "3s", Retries: 60, StartPeriod: "30s",
		}
	}
	return svc
}

func traefikLabels(router, domain string, port int) map[string]string {
	return map[string]string{
		"traefik.enable":                                                "true",
		"traefik.docker.network":                                        plan.ProxyNetwork,
		"traefik.http.routers." + router + ".rule":                      "Host(`" + domain + "`)",
		"traefik.http.routers." + router + ".entrypoints":               "websecure",
		"traefik.http.routers." + router + ".tls":                       "true",
		"traefik.http.services." + router + ".loadbalancer.server.port": strconv.Itoa(port),
	}
}

func shellJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = shellQuote(arg)
	}
	return strings.Join(quoted, " ")
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`&|;<>()*?[]#~!") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
