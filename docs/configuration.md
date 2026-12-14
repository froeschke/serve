# Configuration

Serve needs no configuration for a conventional Laravel project. `serve.yaml`
is optional and versioned.

## Precedence

1. Built-in Serve defaults.
2. Global config (`~/Library/Application Support/serve/config.yaml` on macOS,
   `~/.config/serve/config.yaml` on Linux).
3. Detection from `.env`, `composer.json`, `composer.lock`, `package.json` and
   lockfiles.
4. Project `serve.yaml`.
5. Command flags.
6. `compose.files` overrides, applied last by Docker Compose to the container
   specification.

Unknown YAML keys are rejected with a suggestion. `serve config validate`
checks a file without starting anything.

## Project `serve.yaml`

```yaml
version: 1

name: shop                       # influences the default domain
domain: shop.localhost           # exactly one label under .localhost
framework: laravel               # laravel | node (standalone Node frontend repo)

php:
  version: "8.3"                 # otherwise resolved from Composer
  extensions: [imagick]          # additive; must have a known recipe
  dockerfile: docker/php/Dockerfile

node:
  enabled: auto                  # auto | true | false
  version: "22"
  package_manager: npm           # npm | pnpm | yarn
  script: dev
  directory: frontend            # package.json location; auto-detected by default
  dev_server: auto               # auto | vite | node
  port: 3000                     # defaults to 5173 (Vite) or 3000 (Node server)

services:
  database:
    driver: postgres             # sqlite | postgres | mysql | mariadb | none
    version: "17"
    database: shop
    pgvector: auto               # true enables the vector extension on postgres
    expose_port: false           # bind 127.0.0.1 only when true
    port: 5432
  redis:
    enabled: auto
  mailpit:
    enabled: auto
  floci:
    enabled: auto
    bucket: shop-local
  queue:
    enabled: auto
    workers: 1
    command: php artisan queue:listen --sleep=1 --tries=1
  scheduler:
    enabled: auto

routing:
  https: auto                    # v1 is HTTPS-only
  additional_domains: []         # reserved for future routes

workspace:
  clone_data: auto
  clone_uploads: auto
  clone_s3: false
  background_processes: true     # false disables workspace queue/scheduler
  post_clone: []                 # strings run with sh -lc in the PHP image
  path: ~/Sites                  # base directory for new worktrees

env:                             # injected into runtime containers
  FEATURE_FLAG: "true"

compose:
  files:
    - compose.serve.yaml         # must stay inside the project root
```

`auto` means “enable when project detection says it is needed”. A boolean or
the strings `true`/`false` are also accepted for toggles.

`node.directory` is relative to the project root and must contain
`package.json`. When omitted, Serve uses the root `package.json`, or finds a
conventional nested frontend such as `frontend/` or `nuxt/` when the root has
no dev server. `node.dev_server` overrides detection: `vite` uses Laravel's Vite
integration, `node` runs the package's dev script as a standalone server, and
`auto` picks based on the script and directory. Standalone dev servers are at
their framework subdomain, such as `https://nuxt.<slug>.localhost` or
`https://next.<slug>.localhost` (`node.<slug>.localhost` when no framework is
detected); Vite at `https://vite.<slug>.localhost`.

Cloudflare quick tunnels are not configured in `serve.yaml`. Start one on demand
with `serve tunnel [service]`; see [Networking](networking.md).

## Global config

```yaml
version: 1
proxy:
  image: traefik:v3.8.0
  http_port: 80
  https_port: 443
certs:
  provider: auto                 # auto | mkcert | internal
node:
  version: "22"
php:
  version: ""                    # force a default PHP minor
workspace:
  root: ~/Sites
```

`SERVE_CONFIG_DIR`, `SERVE_DATA_DIR` and `SERVE_STATE_DIR` relocate storage.
They are primarily useful for tests and disposable fixtures.

## Inspecting configuration

```bash
serve config show                # effective settings and plan, redacted
serve config explain             # source of each major decision
serve config validate            # parse and validate serve.yaml
serve config compose             # fully merged Compose, redacted
```

`serve config compose` runs `docker compose config`, so it requires the Docker
CLI but not a running environment.

## Secrets and redaction

Database passwords, `APP_KEY`, SMTP credentials and credentials embedded in
URLs are redacted in `serve plan`, `serve config show`, `serve config compose`,
and plan snapshots. Secrets live under Serve's state directory with mode
`0600`; they are not written into `serve.yaml` or the repository.
