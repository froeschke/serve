---
name: serve
description: Operate Laravel projects managed by the Serve CLI (`serve`). Serve runs each project in an isolated Docker Compose stack behind a shared Traefik HTTPS proxy, with `*.localhost` domains, managed database/Redis/Mailpit/S3 services, Vite or standalone Node frontends, and Git worktree workspaces. Use when starting, stopping, inspecting or debugging a Serve environment; running artisan, Composer, npm, PHP or tests inside its containers; changing `serve.yaml`; managing workspaces, snapshots, logs, certificates or Cloudflare tunnels; or deciding which `serve` command to use. Includes safety rules for destructive commands and secret handling.
metadata:
  version: 0.1.0
---

# Serve

Serve is a single Go binary that turns a Laravel project into a reproducible
Docker Compose environment. It never edits `/etc/hosts`, never runs migrations
or seeders, and `serve down` never deletes data. Workspaces are native Git
worktrees; each environment has its own domain, database, Redis, Mailpit, S3
storage and running services.

## First contact

Before changing anything:

1. Confirm the CLI exists: `serve version`. If it is missing, stop and ask how
   the project is meant to run; do not install or replace the toolchain.
2. Work from the project root (the directory containing `artisan`), or pass
   `--project <path>` to target another checkout. Serve walks parent directories
   to find the project, so a subdirectory usually resolves to the right root.
3. Inspect state instead of guessing:
   - `serve status --json` — environment, URLs, service health and proxy state.
   - `serve plan --json` — resolved runtime plan without side effects.
   - `serve config explain` — why each service/version was selected.
   - `serve doctor` — Docker, ports, certificates and storage.
4. Prefer Serve commands over the host toolchain. The host may not have the
   right PHP, Node or database, and host commands can talk to the wrong
   `localhost` service.
5. Ask before a destructive operation. See [Safety](#safety).

If Docker is unreachable, start Docker Desktop or the Docker Engine service.
Serve does not start Docker for you.

## Core rules

- **Use the container toolchain.** `serve artisan`, `serve composer`,
  `serve npm`, `serve exec -- ...`, not host `php`, `composer`, `npm` or
  `docker compose exec`.
- **Do not rewrite `.env` for local infrastructure.** Serve injects `APP_URL`,
  database, Redis, SMTP, S3 and session values at runtime. Inspect them with
  `serve config explain`; put project-wide Serve overrides in `serve.yaml`
  under `env:`.
- **Do not edit generated files.** Generated Compose, PHP, Nginx and Vite files
  live in Serve's data directory. Override containers with `compose.files` or
  configure Serve through `serve.yaml`.
- **Do not bypass routing.** Access applications through
  `https://<slug>.localhost`, not container IPs or published database ports.
  Serve never edits DNS or `/etc/hosts`; do not do it for Serve either.
- **Keep data.** `serve down`, `serve restart` and `serve up` preserve volumes.
  Never run `docker compose down -v`, `docker volume rm`, or delete Serve's
  data/state directories to fix a problem.
- **Use machine-readable output.** Add `--json` when you need to parse a
  result; add `--quiet` to reduce progress noise in scripts. Do not append
  `--json` to `serve artisan`, `serve composer` or `serve npm`; those pass all
  trailing arguments to the tool.
- **Avoid interactive commands in automation.** `serve shell`,
  `serve db connect` and `serve logs --follow` block. Use
  `serve exec --no-tty -- ...`, `serve logs <service> --tail 200`, and
  command-line database tools instead.

## Environment model

Each environment has exactly one application label under `.localhost`:

| Service | URL |
| --- | --- |
| Application | `https://<slug>.localhost` |
| Mailpit | `https://mail.<slug>.localhost` |
| Vite (Laravel root) | `https://vite.<slug>.localhost` |
| Standalone Node frontend | `https://<framework>.<slug>.localhost` (`nuxt`, `next`, ...; `node` if unknown) |
| Floci S3 | `https://s3.<slug>.localhost` |
| Dashboard (all projects) | `https://localhost` |
| Cloudflare quick tunnel | random `https://*.trycloudflare.com`, on demand |

Service IDs used by `serve logs`, `serve exec --service` and
`serve restart --service` include `php`, `web`, `db`, `redis`, `mailpit`,
`floci`, `queue`, `queue-2`, `scheduler`, `node` and `tunnel`. Which ones exist
depends on detection and `serve.yaml`.

## Choose the command

| Need | Command |
| --- | --- |
| Start or apply configuration | `serve up` |
| Start and rebuild the PHP image | `serve up --build` |
| Stop, preserve all data | `serve down` |
| Stop every project, proxy and dashboard | `serve poweroff` |
| Restart everything | `serve restart` |
| Restart one service | `serve restart --service queue` |
| Run Artisan | `serve artisan <args...>` |
| Run any PHP-container command | `serve exec -- <command>` |
| Run Composer | `serve composer <args...>` |
| Run npm | `serve npm <args...>` |
| Run pnpm/Yarn in the Node image | `serve exec --service node -- pnpm <args...>` |
| Show recent application/service logs | `serve logs php --tail 200` |
| Inspect runtime plan | `serve plan --json` |
| Explain resolved configuration | `serve config explain` |
| Validate `serve.yaml` | `serve config validate` |
| Show merged Compose (redacted) | `serve config compose` |
| Open a URL | `serve open`, `serve open --service mail` |
| Database shell | `serve db connect` (interactive) |
| Save database | `serve snapshot create <name>` |
| Isolate a feature in a worktree | `serve workspace create <name>` |
| Expose a running service publicly | `serve tunnel [service]` |
| Check the host | `serve doctor` |

Full command and flag reference: [references/commands.md](references/commands.md).

## Common workflows

### Start the environment and verify it

```sh
serve up
serve status --json
```

`serve up` is idempotent: it applies configuration changes, starts missing
services, and preserves data. If it reports a diagnostic, fix the reported
cause rather than deleting state. `serve up --build` forces a PHP image rebuild;
use it after changing `php.extensions` or the PHP base version.

### Run application commands

```sh
serve artisan migrate
serve artisan test
serve artisan route:list
serve composer install
serve composer require vendor/package
serve npm install
serve npm run build
serve exec -- php -v
serve exec --service node -- pnpm run build
serve exec --no-tty -- php artisan migrate --force
```

Migrations and seeders are never automatic. Run them explicitly when the task
requires them. Add `--no-interaction` to Artisan commands that support it when
running non-interactively. `serve npm` runs the `npm` executable; use
`serve exec --service node -- <package-manager>` for pnpm or Yarn.

### Change configuration

Edit `serve.yaml`, then validate and apply:

```sh
serve config validate
serve up
```

Use `serve.yaml` for Serve decisions (PHP version/extensions, database driver,
Redis, queue workers, Node frontend, workspace behavior, runtime `env:` and
Compose overrides). Use the application's `.env` only for application values
that belong there. Serve copies `.env.example` to `.env` once when `.env` is
missing, and never overwrites an existing `.env`. Full schema:
[references/configuration.md](references/configuration.md).

### Debug a failing environment

Work from cheap and read-only to expensive:

```sh
serve doctor
serve status --json
serve config explain
serve plan --json
serve logs php --tail 200
serve logs node --tail 200
```

Narrow by service: `web` (Nginx/Traefik routing), `php` (application errors),
`db`, `redis`, `queue`, `scheduler`, `node`, `mailpit`, `floci`, `tunnel`.

Do not restart or destroy everything first. A common cause is a service that
was never planned: check `serve plan` before assuming Redis, S3, a queue worker
or a Node server should exist. Detailed symptom/fix pairs:
[references/troubleshooting.md](references/troubleshooting.md).

### Isolate parallel work with a workspace

```sh
serve workspace create payments
serve workspace path payments
serve workspace status payments --json
```

A workspace is a real Git worktree with an independent stack, domain, database
and data volumes. It does not copy uncommitted changes; commit or stash first.
Operate it with `serve workspace up|down|exec|resume|refresh|remove`, or `cd`
into its path and use normal Serve commands. Details:
[references/workspaces.md](references/workspaces.md).

### Save or restore data

```sh
serve snapshot create before-change
serve snapshot list
serve snapshot restore before-change
```

Snapshots are gzipped database dumps (or a SQLite file copy) and contain
application data. `restore` replaces the current database. Confirm before
restoring or deleting a snapshot.

### Expose a service publicly

```sh
serve tunnel            # primary application service (web)
serve tunnel mailpit
serve tunnel stop
```

The URL is random, ephemeral and publicly reachable. Never start a tunnel for
data you would not publish. The tunnel bypasses Traefik, so absolute URL
generation may need trusted-proxy or `ASSET_URL`/`APP_URL` changes.

## Safety

These commands can delete data or publish it. Do not run them unless the user
explicitly asked for that outcome:

- `serve destroy --yes` — stops and unregisters an environment;
  `--volumes` also deletes its data.
- `serve workspace remove --purge --yes` — deletes workspace volumes.
- `serve workspace remove --delete-worktree` — deletes the Git checkout;
  `--force` discards dirty, untracked or ignored files.
- `serve workspace refresh --yes` — replaces workspace data from the source.
- `serve snapshot restore` — overwrites the current database.
- `serve snapshot delete` — deletes a saved dump.
- `serve certs trust` — changes the host trust store and may prompt for an
  administrator password.
- `serve tunnel` — exposes a service to the public internet.
- `serve down` is normally safe; it never deletes volumes.

Never run `docker compose down -v`, `docker volume rm`, `docker system prune
--volumes`, `git worktree remove --force`, or `rm -rf` against Serve's data
directories or a managed worktree as a shortcut. If a command refuses because
of dirty files or references, fix that condition or ask the user.

Secrets are generated by Serve and stored with mode `0600`. Do not print,
copy or commit them. `serve plan`, `serve config show`, `serve config compose`
and plan snapshots redact credentials, but logs and shell output may not. Do
not dump the container environment to diagnose a problem.

## Reference files

| Read | When |
| --- | --- |
| [references/commands.md](references/commands.md) | You need exact commands, flags or safe alternatives |
| [references/configuration.md](references/configuration.md) | You are editing `serve.yaml`, global config or environment injection |
| [references/troubleshooting.md](references/troubleshooting.md) | A stack, route, database, Node or certificate check is failing |
| [references/workspaces.md](references/workspaces.md) | You are creating, operating, refreshing or removing a workspace |

If the installed Serve version disagrees with this skill, trust `serve --help`,
`serve <command> --help`, and `serve config explain` over these instructions.
