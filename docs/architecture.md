# Architecture

Serve is a Go CLI that turns a detected project into a deterministic Docker
Compose stack. Parsing, detection and planning are pure; only the app layer
writes files or talks to Docker.

## Runtime topology

```
serve (Cobra CLI)
  -> app orchestrator
      -> framework adapter (Laravel)
      -> composer/env/node inspection
      -> service planner + pinned versions
      -> Compose renderer
      -> Docker/Compose CLI adapter
      -> shared Traefik proxy + certificates
      -> registry, secrets and snapshots in Serve's state/data directories
```

Every environment is one Compose project named `serve-<slug>-<hash>`. Only
`web`, `mailpit`, `floci`, and the Node dev-server service (Vite or a
standalone frontend) publish routes through the global `serve-proxy` network.
Databases, Redis, SMTP and S3 stay on the private project network.
`serve tunnel` adds an on-demand `tunnel.compose.yaml` overlay with a profiled
`cloudflared` service; its public hostname is read from container logs, not
planned.

## Packages

- `cmd/serve` – process entry point and signal handling.
- `internal/cli` – Cobra commands, text/JSON rendering, doctor output.
- `internal/app` – lifecycle orchestration, registry allocation, cloning,
  snapshots, config explanation and destruction.
- `internal/project` – canonical paths, slugs and stable IDs.
- `internal/git` – argument-array Git adapter, worktrees and dirty checks.
- `internal/state` – XDG/platform paths, atomic files, registry, locks and
  environment secrets.
- `internal/config` – strict `serve.yaml` and global config schemas.
- `internal/composer` – manifest/lock parsing, constraints and extensions.
- `internal/env` – dotenv parsing and redaction.
- `internal/node` – package manager, Node version, package directory and
  Vite/standalone dev-server detection.
- `internal/toolconfig` – host Composer/npm/Git configuration mounts.
- `internal/framework` – adapter boundary and file loading.
- `internal/framework/laravel` – Laravel detection, requirements and `.env`
  preparation.
- `internal/plan` – typed `RuntimePlan`, `ServicePlan` and diagnostics.
- `internal/services` – pinned image tables, extension recipes, service planner
  and Dockerfile generation.
- `internal/compose` – deterministic Compose rendering and redaction.
- `internal/docker` – Docker/Compose CLI adapter.
- `internal/dashboard` – embedded read-only dashboard and JSON API.
- `internal/certs` – mkcert/internal CA generation, status, trust and renewal.
- `internal/proxy` – global Traefik stack, routes and status.
- `internal/doctor` – read-only host checks.
- `internal/assets` – embedded PHP, Nginx and Vite wrapper templates.

## Lifecycle

`serve Resolve` performs discovery, allocates or adopts an environment in the
registry, detects the framework, builds a `RuntimePlan`, and persists URLs. It
does not start containers.

`serve Up` then:

1. requires Docker;
2. lets the framework prepare safe local files (`.env` only when absent);
3. validates generated routes;
4. ensures the shared proxy and certificate;
5. writes generated files under Serve's data directory;
6. validates the merged Compose file;
7. builds the PHP image and installs missing Composer dependencies;
8. for a new workspace, starts only data services, clones data, and runs
   post-clone hooks before application writers start;
9. starts the full stack, waits for health, and records the running plan.

`serve Down` runs `docker compose down` without `--volumes`. Generated files,
snapshots, registry records and named volumes survive.

## Plans and determinism

`RuntimePlan` is the contract between planning and side effects. It contains the
project identity, domain, service list, resolved environment, URLs, PHP
strategy, database/Redis/Mailpit/Floci decisions, generated file paths and
diagnostics. `serve plan --json` prints a redacted plan; `serve up` stores a
timestamped plan snapshot under `Serve/snapshots/<project-id>/`.

Images are pinned in `internal/services/versions.go`; `latest` is never used.
Project PHP images derive from `serversideup/php` and remap `www-data` to the
host UID/GID during the build. Compose output is generated from typed plans
rather than string templates, so repeated runs produce the same service
structure.

## Extension points

A new framework implements `framework.FrameworkAdapter` (`Detect`, `Inspect`,
`Prepare`). Laravel-specific behavior stays in `internal/framework/laravel`.
Service decisions are centralized in `internal/services/planner.go`; the
orchestrator does not import Laravel packages.

A project can override generated containers with `compose.files` in
`serve.yaml`. Compose performs the merge; Serve validates the merged result and
redacts secrets for display.
