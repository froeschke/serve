# Serve command reference

This is an operational cheat sheet. For the authoritative surface of the
installed binary, run `serve --help` or `serve <command> --help`.

## Global flags

| Flag | Effect |
| --- | --- |
| `--json` | Emit machine-readable JSON on stdout. Not available for passthrough commands (`artisan`, `composer`, `npm`). |
| `--quiet`, `-q` | Suppress progress output. Errors still go to stderr. |
| `--project <path>` | Target a project instead of the current directory. |

Global flags can generally appear before or after the subcommand. Commands that
accept a positional `[path]` also target a checkout, for example
`serve status ~/Sites/shop`.

Serve discovers a project by walking up from the working directory to find
`artisan`, `composer.json`, `.git` or `serve.yaml`. Linked worktrees are adopted
automatically when a primary environment is registered.

## Lifecycle

| Command | Meaning |
| --- | --- |
| `serve up [path]` | Create or update the environment. Idempotent; preserves data. Flags: `--build`, `--open`, `--allow-remote`. |
| `serve down [path]` | Stop containers and keep every named volume, snapshot and generated file. |
| `serve poweroff` | Stop every registered environment, the shared proxy and the dashboard. Alias: `shutdown`. Preserves data and generated files; takes no path. |
| `serve restart [path]` | Stop and start the stack. Flag: `--service <id>` restarts one service. Also accepts `--build`, `--open`, `--allow-remote`. |
| `serve destroy [path] --yes` | Destructive: stop and unregister the environment. `--volumes` deletes named data volumes. |
| `serve setup [--trust]` | Run host checks and optionally trust Serve's local CA. |
| `serve doctor` | Read-only checks: Docker, Compose, ports, certificates, storage. |

`serve up --allow-remote` keeps a non-local database instead of refusing to
replace it. Do not pass it unless the user intends to keep that remote database.

## Inspection

| Command | Output |
| --- | --- |
| `serve status [path]` | Project ID, root, URL, proxy/dashboard state, services, Docker errors. Use `--json` for parsing. |
| `serve ps [path]` | Containers for this project only. |
| `serve logs [service...]` | Container logs. Flags: `--tail <n>` (default 200), `--follow`/`-f`. |
| `serve plan [path]` | Resolved runtime plan without side effects. `--json` is redacted. Flag: `--allow-remote`. |
| `serve config show [path]` | Effective configuration and plan, redacted. |
| `serve config explain [path]` | Source of each major decision. Also `serve config --explain`. |
| `serve config validate [path]` | Parse and validate `serve.yaml`; starts nothing. |
| `serve config compose [path]` | Fully merged Compose, redacted. Requires the Docker CLI, not a running stack. |
| `serve version` | Version and commit. |

Useful service IDs for logs and exec: `php`, `web`, `db`, `redis`, `mailpit`,
`floci`, `queue`, `queue-2`, `scheduler`, `node`, `tunnel`. Absent services were
not planned; check `serve plan` rather than assuming.

## Application tooling

| Command | Runs |
| --- | --- |
| `serve artisan [--] <args...>` | `php artisan` in the PHP container. |
| `serve composer [--] <args...>` | Composer in the project PHP image. Works outside a project by mounting the current directory as `/app`. |
| `serve npm [--] <args...>` | `npm` in the project Node image, or a standalone Node image outside a project. Always `npm`, never pnpm/Yarn. |
| `serve exec [--service <id>] -- <command>` | Arbitrary command in a container. Defaults to `php`. Add `--no-tty` for non-interactive shells. |
| `serve shell [--service <id>]` | Interactive shell. Defaults to `php`. |
| `serve open [path] [--service app\|mail\|s3\|<framework>\|vite\|node]` | Open a routed URL. The Node framework is `nuxt`, `next`, `sveltekit`, ...; `node` falls back to it. |
| `serve db connect [path]` | Interactive database client; SQLite projects report the file path instead. |

Examples:

```sh
serve artisan about
serve artisan migrate
serve artisan test
serve composer install
serve composer require laravel/pint --dev
serve npm run build
serve exec -- php -m
serve exec --service node -- pnpm install
serve exec --no-tty -- php artisan migrate --force
serve exec --service db -- sh -lc 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "select 1"'
```

The project's PHP/Node image is used when a project resolves, preserving custom
extensions and the project's Node major. One-shot tool containers do not require
the full stack to be running. Host Composer, npm/Yarn and Git configuration are
mounted read-only; SSH agent forwarding is not automatic.

## Database and snapshots

| Command | Meaning |
| --- | --- |
| `serve db connect` | Interactive `psql`, `mysql` or `mariadb`. |
| `serve exec -- php artisan tinker` | Useful for SQLite projects. |
| `serve snapshot create [name]` | Gzipped managed-database dump, or SQLite file copy. |
| `serve snapshot list` | Snapshots for this project. |
| `serve snapshot restore <name>` | Replace the current database from a snapshot. Confirm first. |
| `serve snapshot delete <name>` | Delete a snapshot. Confirm first. |

Database credentials are generated once per environment, stored mode `0600`,
and reused. `up`, `restart` and `down` never rotate them or delete the volume.

## Workspaces

Alias: `serve ws`.

| Command | Meaning |
| --- | --- |
| `serve workspace create <name>` | Create a linked Git worktree, register an isolated environment, clone local data once and start it. |
| `serve workspace list [path]` | List primaries and workspaces for the repository. |
| `serve workspace status <name>` | Observed status, branch, URL and clone state. |
| `serve workspace path <name>` | Absolute path only; suitable for scripts. |
| `serve workspace up <name>` | Start one workspace. Flags: `--build`, `--allow-remote`. |
| `serve workspace down <name>` | Stop one workspace, preserve data. |
| `serve workspace exec <name> [--service <id>] -- <command>` | Run in one workspace. Add `--no-tty` when non-interactive. |
| `serve workspace resume <name>` | Retry a pending or failed one-time data clone. |
| `serve workspace refresh <name> --yes` | Destructive: replace workspace data from its source. |
| `serve workspace remove <name>` | Stop and unregister; keeps worktree and volumes by default. |

`create` flags: `--branch`, `--from`, `--path`, `--source`, `--detach`,
`--no-start`, `--empty`, `--target`. See
[workspaces.md](workspaces.md) before using lifecycle or destructive flags.

`remove` flags: `--delete-worktree` deletes the checkout; `--force` bypasses
dirty/ignored-file checks; `--purge --yes` deletes data volumes. Removing a
workspace never deletes its branch or the primary checkout.

## Project groups

Groups are stored only in the local Serve registry; they are not written to
`serve.yaml` or Git.

| Command | Meaning |
| --- | --- |
| `serve group create <name> <project> <project>...` | Create a local group from registered or new primary projects. |
| `serve group add <name> <project>...` | Add projects to a group. |
| `serve group remove <name> <project>...` | Detach projects and their group workspaces without deleting files or data. |
| `serve group list\|show <name>` | Inspect members and group workspaces. |
| `serve group delete <name>` | Delete group metadata and detach its workspaces. |

`serve up` in a grouped primary starts every primary in the group. Creating a
workspace from a member creates matching worktrees across every Git member;
starting one starts the corresponding workspace in every member. Destructive
and stopping workspace commands remain scoped to the named environment.

## Routing, proxy, certificates, tunnels

| Command | Meaning |
| --- | --- |
| `serve dashboard [--open]` | Ensure the read-only dashboard is running at `https://localhost`. |
| `serve proxy start\|stop\|restart\|status` | Manage the shared Traefik proxy. Stopping it also stops the dashboard. |
| `serve certs status` | Provider, certificate path, trust state and expiry. |
| `serve certs renew` | Regenerate the leaf certificate. |
| `serve certs trust` | Install the local CA in the host trust store; may prompt for an administrator password. |
| `serve tunnel [service]` | Start a Cloudflare quick tunnel; default target is `web:80`. Non-HTTP services are rejected. |
| `serve tunnel stop` | Stop only the tunnel, leave the stack running. |

`serve down` stops the tunnel with the stack. `serve up` preserves a running
tunnel. `serve logs tunnel` shows the cloudflared log. The public hostname is
read from the container log and changes when the tunnel is recreated.

## Command safety labels

Safe to run when diagnosing:

```text
serve version
serve doctor
serve status
serve ps
serve plan
serve config show
serve config explain
serve config validate
serve config compose
serve logs <service> --tail <n>
serve snapshot create
serve snapshot list
serve workspace list
serve workspace status
serve workspace path
```

Requires a deliberate request, not a workaround:

```text
serve destroy --yes
serve destroy --yes --volumes
serve workspace remove --purge --yes
serve workspace remove --delete-worktree
serve workspace remove --force
serve workspace refresh --yes
serve snapshot restore <name>
serve snapshot delete <name>
serve certs trust
serve tunnel [service]
```

`serve down`, `serve restart`, `serve up`, `serve up --build`,
`serve workspace up/down/resume`, `serve proxy restart` and `serve certs renew`
mutate runtime state but preserve application data. They are normal operations,
not destructive cleanup.
