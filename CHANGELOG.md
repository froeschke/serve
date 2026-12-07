# Changelog

## Unreleased

- A coding-agent skill in `skills/serve` teaches agents to operate and
  troubleshoot Serve environments, with separate references for commands,
  configuration, workspaces and troubleshooting. It installs through the
  cross-agent Skills CLI or by symlinking into an agent's skills directory.
- The Vite healthcheck now probes `/@vite/client` instead of `/`. Laravel has
  no root `index.html`, so Vite answered the old probe with 404 and the node
  service never reported healthy.
- The Vite wrapper no longer loads `vite.config.*` a second time. Passing a
  pre-loaded config to `createServer` duplicated the Laravel plugin and its
  middleware, so `/index.html` requests ended the response twice and crashed
  the dev server with `ERR_STREAM_WRITE_AFTER_END`.
- The Vite wrapper is no longer bind-mounted into `node_modules`. `npm ci`
  empties `node_modules` on start, and unlinking the mounted file failed with
  `EBUSY`, leaving the node container in a restart loop. The wrapper is now
  mounted under `/opt/serve` and copied in after the install step.
- `serve tunnel [service]` starts an on-demand Cloudflare quick tunnel in a
  pinned `cloudflare/cloudflared` container. It defaults to the primary
  application service, prints the assigned `*.trycloudflare.com` URL, survives
  `serve up`, and can be stopped alone with `serve tunnel stop` or removed with
  `serve down`. The dashboard shows the tunnel state and public URL. No
  configuration is required.
- PostgreSQL projects can enable pgvector with `services.database.pgvector`,
  or automatically when `pgvector/pgvector` is installed. Serve uses the pinned
  `pgvector/pgvector` image and creates the `vector` extension on fresh and
  existing database volumes.
- Project PHP images now derive from pinned `serversideup/php` FPM releases.
  Extensions are installed with `install-php-extensions`, Composer comes from
  the base image, and `www-data` is remapped to the host UID/GID at build time
  so bind-mounted files stay writable. The PHP container now runs as that
  unprivileged user instead of root.
- Initial Serve implementation: Docker Compose lifecycle, shared Traefik HTTPS
  proxy, internal/mkcert certificates, Laravel detection, pinned PHP images,
  Composer/PHP extension resolution, SQLite/PostgreSQL/MySQL/MariaDB, Redis,
  queue workers, scheduler, Vite/HMR, Mailpit, Floci, snapshots and doctor.
- Git worktree workspaces with one-time data cloning, isolated databases and
  services, adoption of external worktrees, clone recovery/refresh, JSON output
  and safe removal semantics.
- Strict `serve.yaml` schema, Compose overrides, config show/explain/validate/
  compose, `--project`, and explicit destructive commands.
- Host Composer/npm/Yarn/Git configuration is mounted read-only for tooling,
  and `serve composer`/`serve npm` work in empty or non-Serve directories using
  pinned standalone images with the current directory mounted as `/app`.
- `serve dashboard` serves a loopback-only, read-only project status page at
  `https://localhost` with live container health, URLs, branches and
  workspace clone state. The dashboard process is managed with the global proxy
  lifecycle and refreshes every 15 seconds.
- Standalone Node frontend support: nested packages via `node.directory`,
  automatic detection of conventional `frontend/`-style layouts,
  `node.dev_server`/`node.port` overrides, a managed dev server at
  `https://<slug>-node.localhost`, and `HOST`/`PORT` injection. Nuxt, Next,
  SvelteKit, Remix and custom dev servers share one code path; Vite at the
  Laravel root keeps its HMR/`public/hot` integration.
  `package.json`'s `packageManager` version no longer overrides the Node major.
