# Troubleshooting

Start with:

```bash
serve doctor
serve config explain
serve status --json
```

## Docker is not reachable

```
Docker daemon is not reachable
fix: start Docker and run `serve doctor`
```

Start Docker Desktop or the Docker Engine service. Serve does not start Docker
for you. On Linux, make sure your user can access the daemon socket.

## Port 80 or 443 is already in use

`serve doctor` reports a warning when a port is occupied. If another Traefik
instance owns the port, stop it. If a non-Serve process owns it, either stop that
process or change `proxy.http_port`/`proxy.https_port` in the global config.

## HTTPS certificate warning

```bash
serve certs status
serve certs trust
```

`mkcert` is used automatically when available. Without it, Serve creates a
local CA; browsers trust it only after `serve certs trust`. The CA private key is
never mounted into containers.

## `.localhost` does not resolve

Serve never edits hosts files. Modern browsers resolve names like
`shop.localhost` to loopback. If a command-line client does not, use a
client-specific resolve option (for example `curl --resolve`) rather than
changing system DNS. Nested names such as `mail.shop.localhost` are rejected by
design.

## The application shows a database error

Check that `.env` points at the driver Serve planned:

```bash
serve config explain
serve status
serve logs db php
```

If `.env` points at a remote host, Serve refuses to silently redirect it. Set
`services.database.driver` in `serve.yaml` or pass `--allow-remote` when that is
intentional. Migrations are never automatic:

```bash
serve artisan migrate
```

## Queue worker restarts continuously

A worker exits when the queue command itself exits, for example if `artisan` is
a stub or the queue connection is `sync`. Serve does not start a worker for
`sync`. Inspect logs:

```bash
serve logs queue
```

## A Node frontend is not detected

Check `serve plan`. Serve reads `package.json` from `node.directory` when set,
otherwise from the project root, then from conventional `frontend/`, `client/`,
`web/`, `app/`, `ui/` or `nuxt/` directories. For a monorepo:

```yaml
node:
  directory: frontend
  dev_server: node
  port: 3000
```

`serve logs node` shows install and dev-server output. Standalone dev servers
default to port `3000`; set `node.port` if the framework listens elsewhere.
Vite at the Laravel project root uses the separate `<slug>-vite` route instead.

## Vite assets or HMR fail

Check `serve logs node` and confirm `https://<slug>-vite.localhost` is reachable.
Serve sets `SERVE_VITE_*` variables and writes the managed `public/hot` file. A
custom Vite config that overrides `server.hmr` or `server.host` may need a
project-specific change. Remove a stale `public/hot` only when the Node service
is stopped; Serve removes its own managed file on shutdown.

## S3 uploads work server-side but presigned URLs fail

Presigned URLs are signed for the internal endpoint (`http://floci:4566`),
which browsers cannot resolve. Use server-side uploads or a custom public
endpoint. See `docs/networking.md`.

## A workspace clone failed

The workspace is marked `failed`; application processes are not started against
a partial restore. The source is untouched. Fix the reported provider error,
then:

```bash
serve workspace resume <name>
```

If the database must be replaced rather than resumed:

```bash
serve workspace refresh <name> --yes
```

Refresh takes a database snapshot first when the workspace is running, stops the
stack, resets only workspace data, and clones again.

## A workspace cannot be removed

`serve workspace remove` refuses dirty checkouts and ignored files:

```
worktree ... has uncommitted changes
```

Commit or stash local work, then retry. `--force` bypasses the check; it does not
delete data volumes or the worktree unless `--delete-worktree` is also passed.
`--purge` deletes volumes and requires `--yes`.

## `serve destroy` refuses to run

`destroy` requires `--yes` and will not remove a primary checkout while
workspaces still reference it. Remove workspaces first. Without `--volumes`,
named data volumes are preserved even though the environment is unregistered.
