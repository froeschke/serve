# Serve

Serve runs Laravel applications in local Docker Compose stacks with a shared
Traefik proxy, trusted HTTPS on `*.localhost`, a managed database, Redis,
queue workers, the scheduler, Vite, standalone Node frontends (Nuxt, Next,
SvelteKit and similar), Mailpit and optional Cloudflare quick tunnels. Every
workspace is a native Git worktree with its own isolated stack.

Serve is a single Go binary. It never edits `/etc/hosts`, never configures DNS,
never runs migrations or seeders, and never deletes project data on `serve down`.

## Requirements

- macOS or Linux (Windows is supported for path resolution but not tested yet)
- Docker Engine or Docker Desktop with Compose V2
- Go 1.27+ to build from source
- Optional: [mkcert](https://github.com/FiloSottile/mkcert). Without it, Serve
  uses its own local CA.

## Install

```sh
go build -o bin/serve ./cmd/serve
# or
go install github.com/froeschke/serve/cmd/serve@latest
```

## Quick start

```sh
cd path/to/laravel-app
serve up
```

The first run:

1. Detects Laravel, PHP constraints, database, Redis, queues, Vite or a
   standalone Node frontend.
2. Generates a PHP image based on
   [`serversideup/php`](https://serversideup.net/open-source/docker-php/), plus
   an Nginx config and a Compose file under Serve's data directory. Nothing is
   written into the project except `.env` (copied from `.env.example` when
   missing) and `public/storage` (Laravel's storage link).
3. Builds the PHP image and runs `composer install` when `vendor/autoload.php`
   is missing.
4. Starts the stack behind the shared HTTPS proxy.

Open `https://<project>.localhost`. Run `serve down` to stop this project, or
`serve poweroff` to stop every project, the shared proxy and the dashboard;
named volumes and project files are preserved.

## Composer and npm outside a project

`serve composer` and `serve npm` also work in an empty or non-Laravel directory.
The current directory is mounted as `/app`:

```sh
mkdir my-app && cd my-app
serve composer create-project laravel/laravel .

mkdir frontend && cd frontend
serve npm create vite@latest . -- --template react
```

Inside a resolvable project, the same commands use the project's PHP or Node
image so custom extensions and the project's Node version are preserved. They
run as one-shot containers, so they also work while the full stack is stopped.

Host Composer configuration (`COMPOSER_HOME` or `~/.config/composer` /
`~/.composer`) and npm/Yarn files (`~/.npmrc`, `~/.yarnrc`, `~/.yarnrc.yml`)
are mounted read-only. Composer authentication tokens, private registry
credentials and Git user configuration therefore work inside the container
without copying secrets into Serve's state. `COMPOSER_AUTH` is forwarded when
set in the host environment.

SSH agent/private-key forwarding is intentionally not automatic; use HTTPS
tokens in Composer/npm configuration for private repositories.

## Node frontends

A Laravel project can keep a separate Node frontend (Nuxt, Next, SvelteKit,
Remix, a custom Vite app, and so on) in a subdirectory. Serve finds a
conventional `frontend/`, `client/`, `web/`, `app/`, `ui/` or `nuxt/`
directory automatically, or you can point at it:

```yaml
# serve.yaml
version: 1
node:
  directory: nuxt
  package_manager: pnpm
  port: 3000
```

The package's own `dev` script runs with the detected package manager and is
proxied at its framework subdomain, for example `https://nuxt.<slug>.localhost`
or `https://next.<slug>.localhost` (falls back to `node.<slug>.localhost` when
no framework is detected). Its lockfile and `package.json` are read from the
configured directory, while Laravel keeps using the project root. HMR and
WebSocket traffic use the same HTTPS origin. `HOST=0.0.0.0` and
`PORT=<node.port>` are set for the dev process; use `node.port` when the
framework does not listen on the generic default `3000`.

Vite at the Laravel project root keeps its dedicated integration:
`https://vite.<slug>.localhost` and the managed `public/hot` file. To expose a
root-level non-Vite dev server, set `node.dev_server: node`.

Framework-specific settings such as API URLs belong in `env:`, which is
injected into the Node container as well:

```yaml
env:
  NUXT_API_BASE: http://web
  NUXT_PUBLIC_API_BASE: https://shop.localhost
```

### Node-only frontends as their own project

A repository that is only a Node frontend — no Laravel beside it — can be its
own Serve project. Serve detects a root `package.json` with a dev-server
script (Nuxt, Next, SvelteKit, Remix, Astro, Angular, Gatsby) and plans a
single-service stack: the dev server answers the project domain directly, so
Nuxt lives at `https://<project>.localhost` without a framework subdomain.

```sh
cd ~/Workspaces/my-project/shop-frontend
serve up
```

`serve.yaml` is optional. Set `framework: node` for an unusual layout, and use
`env:` for API URLs. There is no PHP, database, Redis, mail or S3 service, and
Laravel-only settings (`php.*`, `services.database`, and similar) are rejected
at planning time instead of being ignored.

```yaml
version: 1
framework: node
env:
  API_URL: https://shop.localhost/api
```

## Cloudflare quick tunnels

Start a temporary public `*.trycloudflare.com` URL without a Cloudflare account
or DNS configuration:

```sh
serve up
serve tunnel            # tunnels the primary application service (web)
serve tunnel mailpit    # or pick a service on the project network
serve tunnel stop       # stop just the tunnel, keep the stack running
```

Serve starts a pinned `cloudflare/cloudflared` container and prints the assigned
public URL. The hostname is random, changes whenever the tunnel container is
recreated, and Cloudflare does not guarantee uptime for quick tunnels.
`serve logs tunnel` shows the tunnel log, and `serve down` stops the tunnel with
the rest of the stack.

Only the chosen service is tunnelled. Serve's local HTTPS proxy is bypassed, so
the application sees the public hostname. If your application generates
absolute asset URLs, check that it trusts proxy headers or set
`ASSET_URL`/`APP_URL` as appropriate for remote access. Quick tunnels are
ephemeral and public; do not start one for data you would not publish.

## Dashboard

Open `https://localhost` for a read-only view of every registered
project, grouped by repository with its primary checkout and workspaces,
including local group membership and group workspace labels, live service
health, URLs, branches, clone status and a running
Cloudflare quick tunnel with its public URL. The dashboard starts and stops
with the global proxy and needs no explicit port.
`serve dashboard --open` ensures it is running and opens it.

## Commands

| Command | Purpose |
| --- | --- |
| `serve setup [--trust]` | Check Docker, ports, certificates and storage. |
| `serve up [path]` | Start or update the environment. Safe to re-run. |
| `serve down [path]` | Stop containers, keep all data. |
| `serve poweroff` | Stop every environment, the shared proxy and the dashboard. |
| `serve restart [path]` | Stop and start again. |
| `serve status [path]` | Show project, URL, proxy and service state. |
| `serve ps [path]` | Show this project's containers. |
| `serve dashboard` | Open the proxy-served dashboard at `https://localhost`. |
| `serve logs [service...]` | Stream logs (`--follow`, `--tail`). |
| `serve exec -- <cmd>` | Run a command in the PHP container. |
| `serve shell` | Open `bash` in the PHP container. |
| `serve artisan <args...>` | Run `php artisan`. |
| `serve composer <args...>` | Run Composer in the project image or standalone from the current directory. |
| `serve npm <args...>` | Run npm in the project Node image or standalone from the current directory. |
| `serve db connect` | Open a database client. |
| `serve open [path]` | Open the application URL. |
| `serve tunnel [service]` | Start a Cloudflare quick tunnel to a running service. |
| `serve plan [path]` | Print the resolved runtime plan without side effects. |
| `serve config show\|explain\|validate\|compose` | Inspect the effective configuration. |
| `serve doctor` | Check Docker, ports, certificates and storage. |
| `serve proxy start\|stop\|restart\|status` | Manage the shared Traefik proxy. |
| `serve certs status\|renew\|trust` | Manage the local certificate and CA trust. |
| `serve workspace create\|list\|status\|path` | Create and inspect Git worktree workspaces. |
| `serve workspace up\|down\|exec\|resume\|refresh` | Operate one workspace. |
| `serve workspace remove <name>` | Stop and unregister a workspace (preserves worktree/data by default). |
| `serve group create\|add\|remove\|list\|show\|delete` | Manage local-only groups of projects. |
| `serve snapshot create\|list\|restore\|delete` | Save and restore database dumps. |
| `serve destroy [--volumes] --yes` | DESTRUCTIVE: stop and unregister an environment. |

Global flags: `--json` keeps stdout machine-readable, `--quiet` suppresses
progress output, and `--project <path>` targets a project instead of the current
directory.

## Agent skills

A coding-agent skill lives in [`skills/serve`](skills/serve/SKILL.md). It teaches
an agent how to inspect, operate and troubleshoot a Serve environment: which
commands to prefer, how the generated stack is meant to be changed, how to run
Artisan/Composer/npm in the right container, and which operations can delete
data or publish a service.

Install it with the cross-agent [Skills CLI](https://skills.sh):

```sh
npx skills add froeschke/serve --skill serve
npx skills add froeschke/serve --skill serve -g   # user-wide instead of project
```

Or symlink the skill directory where your agent discovers skills. `~/.agents/skills`
covers Codex, Cursor, Gemini CLI and OpenCode; Claude Code uses
`~/.claude/skills`:

```sh
mkdir -p ~/.agents/skills
ln -s "$PWD/skills/serve" ~/.agents/skills/serve

# Claude Code
mkdir -p ~/.claude/skills
ln -s "$PWD/skills/serve" ~/.claude/skills/serve
```

A symlink keeps the skill current when the repository is updated. For a
project-local install, use `.agents/skills/serve`, `.opencode/skills/serve` or
`.claude/skills/serve`. The skill has no runtime dependencies beyond the `serve`
binary itself and loads its detailed references only when a task needs them.

## Documentation

- [Architecture](docs/architecture.md)
- [Dashboard](docs/dashboard.md)
- [Configuration](docs/configuration.md)
- [Laravel support](docs/laravel.md)
- [Composer and npm tooling](docs/tooling.md)
- [Networking and HTTPS](docs/networking.md)
- [Workspaces](docs/workspaces.md)
- [Project groups](docs/groups.md)
- [Services](docs/services.md)
- [Troubleshooting](docs/troubleshooting.md)

## How routing works

- The application is served at `https://<slug>.localhost`.
- Mailpit is at `https://mail.<slug>.localhost`.
- Vite HMR is at `https://vite.<slug>.localhost` (WebSocket over TLS).
- A standalone Node frontend is at its framework subdomain, such as
  `https://nuxt.<slug>.localhost` or `https://next.<slug>.localhost`, with HMR
  over the same secure WebSocket origin. In a Node-only project
  (`framework: node`) the dev server answers `https://<slug>.localhost`
  directly.
- The S3 emulator (Floci) is at `https://s3.<slug>.localhost`.
- `serve tunnel` exposes a running service at a random
  `https://<words>.trycloudflare.com` URL.
- Service subdomains are nested under the project domain. Serve never modifies
  host DNS or `/etc/hosts`; `.localhost` names resolve to loopback by
  convention, and the shared certificate is extended with a per-project
  wildcard when a project registers.
- One global Traefik container owns ports 80 and 443 and joins the shared
  `serve-proxy` network. Projects keep service names internal to their own
  network; routed services join `serve-proxy` with project-scoped aliases, so
  names such as `php` or `web` never resolve to another project. Project
  databases, Redis, SMTP and S3 are internal to each project network and are
  never published to the host unless `services.database.expose_port` is
  enabled.

## Certificates

Serve prefers `mkcert` when it is installed. Otherwise it creates a local CA and
a leaf certificate covering `localhost`, `*.localhost` and one wildcard per
registered project (`*.<slug>.localhost`) under Serve's data directory. The
leaf is regenerated automatically when a new project is registered, so
`mail.shop.localhost` and `nuxt.shop.localhost` are covered too. Run
`serve certs trust` once to install the CA in the host trust store (this may
prompt for your password). The CA private key is never mounted into containers.

## Project groups

Group related projects to start and work on them together:

```sh
serve group create acme ~/projects/api ~/projects/web
serve group show acme
cd ~/projects/api
serve up
serve workspace create billing
```

Groups are stored only in Serve's local registry. Starting one primary project
starts every project in its group. Creating a workspace from a grouped project
creates matching worktrees and environments for every member, and starting that
workspace starts every member's workspace. Each project keeps its own stack and
data. Group commands never delete worktrees or volumes. See
`docs/groups.md` for the full behavior.

## Workspaces

Workspaces are real Git worktrees:

```sh
serve workspace create billing
serve workspace status billing
serve workspace path billing
```

`create` makes branch `serve/billing`, clones the primary's local data once,
runs `workspace.post_clone`, and starts the stack. Use `--no-start` to register
only, `--empty` to skip cloning, or `--branch`/`--path`/`--source` to override
defaults. Each workspace gets its own Compose project, domain and data volumes.
Cloning is one-time; the workspace becomes independent afterwards.

`serve workspace remove` preserves the worktree and volumes by default. Use
`--delete-worktree` to delete the checkout (dirty checkouts require `--force`),
and `--purge --yes` to delete data volumes. See `docs/workspaces.md` for the full
lifecycle and recovery rules.

## Configuration

`serve.yaml` is optional. Unknown keys are rejected with suggestions.

```yaml
version: 1

# Optional overrides
name: shop                       # used for the default domain
domain: shop.localhost           # must be a single label under .localhost
framework: laravel               # laravel | node (standalone frontend repo)

php:
  version: "8.3"                 # otherwise resolved from Composer
  extensions: [imagick]          # merged with detected ext-* requirements
  dockerfile: docker/php/Dockerfile  # opt out of the generated image

node:
  enabled: auto                  # auto|true|false
  version: "22"
  package_manager: npm           # npm|pnpm|yarn
  script: dev
  # directory: frontend          # package.json location; auto-detected
  dev_server: auto               # auto|vite|node
  port: 3000                     # defaults to 5173 for Vite, 3000 for a Node server

services:
  database:
    driver: postgres             # sqlite|postgres|mysql|mariadb|none
    version: "17"
    database: shop
    pgvector: auto               # vector extension for postgres
    expose_port: false
    port: 5432
  redis:
    enabled: auto
  mailpit:
    enabled: auto
  floci:
    enabled: auto                # S3 emulator
    bucket: shop-local
  queue:
    enabled: auto
    workers: 1
    command: php artisan queue:listen --sleep=1 --tries=1
  scheduler:
    enabled: auto

routing:
  https: auto                    # v1 always uses HTTPS
  additional_domains: []

workspace:
  clone_data: auto
  clone_uploads: auto
  clone_s3: false
  post_clone:
    - php artisan migrate --force
  path: ~/Sites                  # base directory for new worktrees

env:
  MY_FEATURE_FLAG: "true"

compose:
  files:
    - docker-compose.serve.yaml
```

Global settings live in `~/Library/Application Support/serve/config.yaml`
(macOS) or `~/.config/serve/config.yaml` (Linux):

```yaml
version: 1
proxy:
  image: traefik:v3.8.0
  http_port: 80
  https_port: 443
certs:
  provider: auto                 # auto|mkcert|internal
workspace:
  root: ~/Sites
```

`SERVE_CONFIG_DIR`, `SERVE_DATA_DIR` and `SERVE_STATE_DIR` relocate Serve's
storage, which is useful for tests.

## Data and safety

- Generated files live under Serve's data directory, keyed by a stable project
  ID derived from the canonical path.
- Generated Compose files and secret files are written with mode `0600`.
- `serve down` never passes `--volumes`; data survives.
- `serve plan --json` redacts passwords and credentials in URLs.
- Remote databases are never silently redirected. Set
  `services.database.driver` explicitly or pass `--allow-remote`.
- Unsupported PHP extensions fail planning with an actionable error instead of
  producing an image that cannot build.

## Snapshots

```sh
serve snapshot create before-upgrade
serve snapshot list
serve snapshot restore before-upgrade
```

Snapshots are gzipped database dumps stored under Serve's snapshot directory.
SQLite projects snapshot the database file.

## Limitations

- **Presigned S3 URLs.** Floci is reached through Traefik at
  `https://s3.<slug>.localhost`, but presigned URLs are generated with the
  endpoint the application sees (`http://floci:4566`). Browsers cannot resolve
  the internal hostname, so direct browser uploads to presigned URLs fail.
  Use server-side uploads, or point `AWS_URL` at a host that resolves to the
  emulator.
- **Internal CA trust.** When `mkcert` is not installed, Serve creates its own
  CA. Browsers and tools trust it only after `serve certs trust`, which may
  prompt for an administrator password. The CA private key stays in Serve's
  data directory and is never mounted into containers.
- **Single-label domains only.** `*.localhost` is trusted without host changes,
  so domains such as `shop.localhost` work but `nested.shop.localhost` is
  rejected.
- **PHP extensions.** Extensions without a known install recipe fail planning
  with an actionable error rather than producing a broken image. Add them with
  a custom `php.dockerfile` when you need something exotic.
- **Migrations and seeders are never run.** Serve creates the database and
  application scaffolding only. Run `serve exec -- php artisan migrate` or add
  a command to `workspace.post_clone` yourself.

## Development

```sh
go test ./...
go vet ./...
go build ./cmd/serve
```

The packages are intentionally small:

- `internal/project`, `internal/git`, `internal/state` — identity and storage
- `internal/composer`, `internal/env`, `internal/node` — project inspection
- `internal/framework/laravel` — Laravel adapter
- `internal/services` — pinned versions and the service planner
- `internal/compose` — deterministic Compose rendering
- `internal/docker` — Docker/Compose CLI adapter
- `internal/certs`, `internal/proxy` — shared HTTPS infrastructure
- `internal/app` — lifecycle orchestration
- `internal/cli` — Cobra commands and JSON/text output
