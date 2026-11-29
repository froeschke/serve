# Changelog

## Unreleased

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
