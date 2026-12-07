# Serve troubleshooting

Always start with read-only checks:

```sh
serve doctor
serve status --json
serve config explain
serve plan --json
```

Then read only the relevant logs:

```sh
serve logs php --tail 200
serve logs web --tail 200
serve logs node --tail 200
serve logs queue --tail 200
serve logs tunnel --tail 200
```

Do not begin by restarting everything, deleting volumes or editing generated
files. Most failures are a missing planned service, a mis-detected driver, an
untrusted certificate or a container that failed its health check.

## Docker is not reachable

Symptom: `Docker daemon is not reachable` or `doctor` reports a Docker error.

Start Docker Desktop or the Docker Engine service. On Linux, ensure the user can
access the daemon socket. Serve never starts Docker for you. Re-run
`serve doctor`.

## Ports 80 or 443 are already in use

`serve doctor` warns when a port is occupied. If another Traefik instance owns
it, stop that instance. If an unrelated process owns it, stop that process or
change `proxy.http_port` / `proxy.https_port` in the global config. Do not kill
processes blindly; identify the owner first.

## HTTPS certificate warning

```sh
serve certs status
serve certs trust
```

Serve uses `mkcert` when installed; otherwise it creates a local CA. Browsers
trust it only after `serve certs trust`, which may prompt for an administrator
password. The CA private key is never mounted into containers. If the
certificate expired or the host changed, `serve certs renew`.

## `.localhost` does not resolve

Serve never edits `/etc/hosts`, Windows hosts, resolver configuration or DNS.
Modern browsers resolve single-label `*.localhost` names to loopback. Nested
names such as `mail.shop.localhost` are rejected by design.

For a command-line client that does not resolve it, use a client-specific
option for diagnosis:

```sh
curl --resolve shop.localhost:443:127.0.0.1 https://shop.localhost
```

Do not add Serve domains to `/etc/hosts` and do not disable TLS verification in
application code or tests.

## Traefik returns 404 or 502/504

- 404 usually means no route matched: confirm the planned domain with
  `serve plan` and the labels in `serve config compose`.
- 502/504 usually means Nginx or PHP is not healthy: check
  `serve status`, `serve logs web` and `serve logs php`.
- A stopped stack still leaves the shared proxy running. `serve down` removes
  the project's routes; `serve up` recreates them.

## The application shows a database error

Check that Serve's plan matches what the app expects:

```sh
serve config explain
serve status
serve logs db php
```

If `.env` points at a remote host, Serve refuses to silently redirect it. Set
`services.database.driver` in `serve.yaml` for a managed database, or pass
`--allow-remote` only when keeping the remote database is intentional.

Migrations are never automatic:

```sh
serve artisan migrate
```

If the database has no tables, that is expected on a fresh environment until a
migration is run. If a migration fails, run it explicitly and read the error;
do not delete the volume.

## Queue worker restarts continuously

A worker exits when its command exits, for example if `artisan` is a stub or the
queue connection is `sync`. Serve does not start a worker for `sync`.

```sh
serve logs queue
serve config explain
serve restart --service queue
```

Restarting is appropriate after changing queue code or config. Deleting Redis
or the database is not.

## A Node frontend is not detected

```sh
serve plan
serve logs node
```

Serve reads `package.json` from `node.directory` when set, otherwise from the
project root, then conventional `frontend/`, `client/`, `web/`, `app/`, `ui/` or
`nuxt/` directories. For a monorepo:

```yaml
node:
  directory: frontend
  dev_server: node
  port: 3000
```

Standalone dev servers default to port `3000`; set `node.port` when the
framework listens elsewhere. Vite at the Laravel root uses the separate
`<slug>-vite` route and its managed `public/hot` integration.

## Vite assets or HMR fail

```sh
serve logs node
serve status --json
```

Confirm `https://<slug>-vite.localhost` is reachable and that the project's Vite
config does not override `server.hmr` or `server.host` incompatibly. Serve
injects `SERVE_VITE_*` variables and writes the managed `public/hot` file. Remove
a stale `public/hot` only while the Node service is stopped; Serve removes its
own file on shutdown.

## S3 uploads work server-side but presigned URLs fail

Presigned URLs are signed for the internal endpoint (`http://floci:4566`), which
browsers cannot resolve. Use server-side uploads, or point `AWS_URL` at a host
that resolves to the emulator. This is a documented limitation, not a routing
bug; do not expose the internal S3 port publicly to work around it.

## A workspace clone failed

The workspace is marked `failed`; application processes are not started against
a partial restore, and the source is untouched.

```sh
serve workspace status <name>
serve workspace resume <name>
```

Fix the reported provider error first. If the database must be replaced rather
than resumed:

```sh
serve workspace refresh <name> --yes
```

Refresh takes a database snapshot first when the workspace is running, stops the
stack, resets only workspace data, and clones again. It is destructive to
workspace data; confirm with the user.

## A workspace cannot be removed

`serve workspace remove` refuses dirty checkouts and ignored files:

```text
worktree ... has uncommitted changes
```

Commit or stash local work, then retry. `--force` bypasses the check and can
discard local work. `--delete-worktree` deletes the checkout. `--purge --yes`
deletes volumes. Ask before any of these; the default command keeps both.

## `serve destroy` refuses to run

`destroy` requires `--yes` and will not remove a primary checkout while
workspaces still reference it. Remove those workspaces first. Without
`--volumes`, named data volumes are preserved even though the environment is
unregistered.

## Permission errors in the PHP container

Generated PHP images remap `www-data` to the host UID/GID at build time so
bind-mounted files stay writable. If permissions break after changing PHP
version, a custom `php.dockerfile`, or Docker's user mapping, rebuild:

```sh
serve up --build
```

Do not `chmod -R 777` the project or run application commands as root just to
get past a permission error.

## An unsupported PHP extension fails planning

Serve fails before building when an extension has no install recipe:

```text
unsupported PHP extension(s): foo
fix: remove them from php.extensions or provide a custom php.dockerfile
```

Remove the extension from `php.extensions`, or provide a custom
`php.dockerfile` that installs it. Do not remove the extension from
`composer.json` without understanding the dependency.

## `serve.yaml` is rejected

```sh
serve config validate
```

Unknown keys fail with a suggestion. Fix the key; do not delete validation or
move the setting into a generated file. `serve config explain` shows which
source supplied each effective value.

## A command hangs

`serve shell`, `serve db connect` and `serve logs --follow` are interactive or
long-running. In automation, use `serve logs <service> --tail 200` and
`serve exec --no-tty -- <command>`. Add `--no-interaction` to Artisan commands
that support it.

## A tunnel URL stopped working

Quick tunnels are ephemeral. The hostname changes whenever the tunnel container
is recreated, and Cloudflare does not guarantee uptime.

```sh
serve logs tunnel
serve tunnel stop
serve tunnel
```

The URL is public; anyone who learns it can reach the service. Never start a
tunnel for sensitive data without explicit approval.

## The dashboard is unavailable

```sh
serve proxy status
serve dashboard
```

The dashboard is served by the shared proxy at `https://localhost` and starts
and stops with it. `serve proxy stop` also stops the dashboard. The dashboard is
read-only; it does not start or modify projects.
