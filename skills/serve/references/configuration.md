# Serve configuration reference

Serve works without configuration for a conventional Laravel project. All
project settings are optional; detection from `.env`, `composer.json`,
`composer.lock`, `package.json` and lockfiles fills the gaps.

## Precedence

From lowest to highest:

1. Built-in Serve defaults.
2. Global config (`~/Library/Application Support/serve/config.yaml` on macOS,
   `~/.config/serve/config.yaml` on Linux).
3. Detection from project files.
4. Project `serve.yaml`.
5. Command flags.
6. `compose.files`, applied last by Docker Compose to each container.

Unknown YAML keys are rejected with a suggestion. `serve config validate`
checks the file without starting anything.

## Project `serve.yaml`

```yaml
version: 1

name: shop                       # influences the default domain
domain: shop.localhost           # exactly one label under .localhost
framework: laravel               # laravel | node (standalone frontend repo)

php:
  version: "8.3"                 # otherwise resolved from Composer constraints
  extensions: [imagick]          # additive; each needs a known install recipe
  dockerfile: docker/php/Dockerfile  # replaces the generated PHP image

node:
  enabled: auto                  # auto | true | false
  version: "22"
  package_manager: npm           # npm | pnpm | yarn
  script: dev
  directory: frontend            # package.json location; auto-detected
  dev_server: auto               # auto | vite | node
  port: 3000                     # default 5173 for Vite, 3000 for a Node server

services:
  database:
    driver: postgres             # sqlite | postgres | mysql | mariadb | none
    version: "17"
    database: shop
    pgvector: auto               # true enables pgvector on PostgreSQL
    expose_port: false           # bind 127.0.0.1 only when true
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
  https: auto                    # v1 is HTTPS-only; false is ignored with a warning
  additional_domains: []         # reserved for future routes

workspace:
  clone_data: auto
  clone_uploads: auto
  clone_s3: false
  background_processes: true     # false disables workspace queue and scheduler
  post_clone:                    # sh -lc strings in the PHP image
    - php artisan migrate --force
  path: ~/Sites                  # base directory for new worktrees

env:                             # injected into runtime containers
  FEATURE_FLAG: "true"

compose:
  files:
    - compose.serve.yaml         # must stay inside the project root
```

`auto` means “enable when project detection says it is needed”. Toggles also
accept `true`/`false` as booleans or strings.

## What to edit, and what not to

| Need | Edit |
| --- | --- |
| PHP version or extension | `php.version`, `php.extensions` in `serve.yaml` |
| Custom PHP image | `php.dockerfile` (then rebuild with `serve up --build`) |
| Database driver/version | `services.database` in `serve.yaml` |
| Redis, Mailpit, S3, queue, scheduler | `services.*` in `serve.yaml` |
| Node/Vite/frontend behavior | `node.*` in `serve.yaml` |
| Runtime values for app containers | `env:` in `serve.yaml` |
| Container tuning, ports, extra services | `compose.files` override |
| Application-local values | the project `.env` |
| Generated Compose, Nginx, PHP, Vite files | nothing — they are managed by Serve |

Do not add Serve's injected infrastructure values (`DB_HOST=db`, `REDIS_HOST`,
`MAIL_HOST=mailpit`, `AWS_ENDPOINT`, `APP_URL`) to `.env` to make a container
work. Serve injects them at runtime. If a value is wrong, inspect
`serve config explain` and change the source decision.

Serve copies `.env.example` to `.env` only when `.env` is absent. An existing
`.env` is never overwritten. A missing `APP_KEY` is generated into Serve's
secret store and injected at runtime; it is not written into `.env`.

## PHP

Serve reads `require.php`, `require-dev.php`, `config.platform.php`, PHP
constraints from `composer.lock`, `php.version` in `serve.yaml`, and the global
PHP setting. It chooses the lowest supported PHP minor satisfying every
constraint. An explicit version must also satisfy Composer.

PHP images derive from pinned `serversideup/php` FPM releases. Nginx runs in its
own container. `ext-*` requirements are normalized and combined with Laravel
defaults and `php.extensions`; every extension must have a known install
recipe. Unsupported extensions fail planning with an actionable error. Use
`php.dockerfile` for anything exotic.

After changing PHP version or extensions:

```sh
serve config validate
serve up --build
serve status --json
```

## Database

The driver comes from `.env` (`DB_CONNECTION`, `DB_URL`, `DATABASE_URL`) or
`services.database.driver`.

- `sqlite`: no database container; uses the project file at `DB_DATABASE`.
- `postgres`: pinned PostgreSQL image; `DB_HOST=db`; generated credentials.
- `mysql`: pinned MySQL image; `DB_HOST=db`; generated credentials.
- `mariadb`: pinned MariaDB image; `DB_HOST=db`; generated credentials.
- `none`: no managed database.

A non-local database host is never silently replaced. Set the driver explicitly
or pass `--allow-remote` when that is intentional.

PostgreSQL supports pgvector via `services.database.pgvector: true`, or
automatically when `pgvector/pgvector` is required. The database runs a pinned
`pgvector/pgvector` image and `serve up` ensures the `vector` extension exists.

`expose_port: true` binds the database on `127.0.0.1` only, for host tools such
as a GUI client. Normal application traffic stays on the project network.

Changing the driver on an environment with existing data does not migrate or
delete the old volume. Take a snapshot first, and ask the user before any
cleanup that would delete data.

## Redis

Redis starts when Laravel uses it for queue, cache, sessions or broadcasting
(`QUEUE_CONNECTION`, `CACHE_STORE`/`CACHE_DRIVER`, `SESSION_DRIVER`,
`BROADCAST_CONNECTION`) or when `services.redis.enabled: true`. It is internal
to the project network; `REDIS_HOST` is always `redis`. Workspace Redis starts
empty.

## Mailpit

Mailpit is on by default. SMTP listens internally on `1025`; the UI is
`https://mail.<slug>.localhost`. Serve injects SMTP settings at runtime without
rewriting `.env`. Each environment has its own Mailpit database.

## Floci (S3)

Enable with `services.floci.enabled: true` or `auto` when Laravel uses S3.
Injected settings include:

```dotenv
AWS_ACCESS_KEY_ID=test
AWS_SECRET_ACCESS_KEY=test
AWS_DEFAULT_REGION=us-east-1
AWS_BUCKET=<slug>-local
AWS_ENDPOINT=http://floci:4566
AWS_ENDPOINT_URL=http://floci:4566
AWS_USE_PATH_STYLE_ENDPOINT=true
AWS_URL=https://s3.<slug>.localhost
```

Plain object URLs through `AWS_URL` work. Presigned URLs are signed for the
internal `http://floci:4566` endpoint, which a browser cannot resolve. This is
a documented limitation: prefer server-side uploads or a custom public endpoint
instead of trying to make browser presigned uploads work by editing config
blindly. Real AWS credentials are never forwarded to Floci.

## Queue and scheduler

A queue worker starts only when the effective queue connection is asynchronous
(`database`, `redis`, or another non-`sync` driver). `QUEUE_CONNECTION=sync`
starts no worker. The scheduler runs one `php artisan schedule:work` per
environment.

Restart after changing queue code or configuration:

```sh
serve restart --service queue
serve restart --service scheduler
```

`workspace.background_processes: false` disables both in workspaces.

## Node, Vite and frontends

`node.enabled` controls the Node service. `node.directory` is relative to the
project root and must contain `package.json`. When omitted, Serve uses the root
`package.json`, or finds a conventional nested `frontend/`, `client/`, `web/`,
`app/`, `ui/` or `nuxt/` when the root has no dev server.

`node.dev_server`:

- `vite` — Laravel's Vite integration at `https://vite.<slug>.localhost`; Serve
  manages the `public/hot` file and WSS HMR.
- `node` — run the package's `dev` script as a standalone server at its
  framework subdomain, such as `https://nuxt.<slug>.localhost` (or
  `node.<slug>.localhost` when no framework is detected); `HOST=0.0.0.0` and
  `PORT` are injected.
- `auto` — detect from the script and directory.

Standalone servers default to port `3000`; set `node.port` when the framework
listens elsewhere. Framework-specific API URLs belong in `env:`:

```yaml
env:
  NUXT_API_BASE: http://web
  NUXT_PUBLIC_API_BASE: https://shop.localhost
```

A repository that is only a Node frontend (no Laravel beside it) can be its own
Serve project: `framework: node` with a root `package.json` dev script plans a
single-service stack whose dev server answers `https://<slug>.localhost`
directly. PHP and managed-service settings (`php.*`, `services.database`,
`services.redis`, ...) are rejected for node projects.

`serve npm` always invokes `npm`. For pnpm or Yarn:

```sh
serve exec --service node -- pnpm install
serve exec --service node -- pnpm run build
```

## Workspace settings

- `clone_data` / `clone_uploads` / `clone_s3`: what to copy from the primary
  during one-time workspace creation.
- `post_clone`: strings run with `sh -lc` in the PHP image after the clone and
  before queue workers and the scheduler start. Migrations are explicit; put
  them here or run them yourself.
- `path`: base directory for new worktrees. Must resolve to an absolute path;
  a relative value is resolved from the project root.
- `background_processes: false`: disable workspace queue and scheduler.

## Compose overrides

```yaml
compose:
  files:
    - compose.serve.yaml
```

The file must stay inside the project root and is merged after Serve's generated
Compose file:

```yaml
services:
  php:
    environment:
      FEATURE_FLAG: "true"
  web:
    environment:
      NGINX_ENTRYPOINT_WORKER_PROCESSES_AUTOTUNE: "1"
```

Inspect the merged result, redacted, with `serve config compose`. Do not edit
the generated file under Serve's data directory; it is overwritten.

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

Use this for machine-wide defaults such as proxy ports, Cert provider,
default Node/PHP versions and the worktree root. Prefer project `serve.yaml`
for project decisions.

## Storage and secrets

`SERVE_CONFIG_DIR`, `SERVE_DATA_DIR` and `SERVE_STATE_DIR` relocate Serve's
configuration, generated files and registry/secrets. They are intended for
tests and disposable fixtures; do not redirect them just to work around a
broken environment.

Generated Compose and secret files use mode `0600`. Database passwords,
`APP_KEY`, SMTP credentials and credentials embedded in URLs are redacted in
`serve plan`, `serve config show`, `serve config compose` and plan snapshots.
Secrets live under Serve's state directory, not in `serve.yaml` or the
repository.

Do not print secret files, container environments or `.env` contents when
diagnosing. Share redacted output instead.
