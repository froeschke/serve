# Laravel support

## Detection

Serve recognizes Laravel when the project has `artisan` and `composer.json`
requires `laravel/framework` (or an equivalent Laravel foundation package).
Set `framework: laravel` in `serve.yaml` for unusual layouts. A requested
framework that does not match the directory fails with an actionable error.

## PHP version

Serve reads:

- `require.php` and `require-dev.php`;
- `config.platform.php`;
- PHP constraints from `composer.lock` where present;
- `php.version` in `serve.yaml` and the global config.

It selects the lowest supported PHP minor that satisfies every constraint. An
explicit version must also satisfy Composer. Supported minor/image pairs live in
one table in `internal/services/versions.go`; adding a version there is the only
required change for a new PHP minor. Images are
`serversideup/php:<minor>-fpm-trixie-<release>`, pinned to a ServerSideUp
release. Serve uses the FPM variant and keeps Nginx in its own container.

The generated image remaps `www-data` to the host UID/GID at build time, so
bind-mounted project files stay writable without `sudo`. Composer and
`install-php-extensions` come from the base image; Serve adds `git` and lets
`install-php-extensions` resolve each extension's system packages.

## PHP extensions

`ext-*` requirements from the manifest and lock are normalized and combined
with Laravel defaults and `php.extensions`. Serve validates each extension
against a known table and fails before building when an extension has no
install recipe:

```
unsupported PHP extension(s): foo
fix: remove them from php.extensions or provide a custom php.dockerfile
```

Extensions that are not built into the base image are installed with
`install-php-extensions`, which resolves their system dependencies. A custom
`php.dockerfile` replaces the generated image entirely.

## First start

- If `.env` is missing and `.env.example` exists, it is copied once. An existing
  `.env` is never overwritten.
- A missing `APP_KEY` is generated into Serve's secret store and injected at
  runtime. Serve does not rewrite `.env` to add it.
- `composer install` runs only when `vendor/autoload.php` is absent.
- SQLite files and the `public/storage` link are created when missing.
- Migrations and seeders are never run automatically.

## Queues and scheduler

A queue worker starts only when the effective queue connection is asynchronous
(`database`, `redis`, or another non-`sync` driver). `QUEUE_CONNECTION=sync`
starts no worker. The scheduler defaults to one `php artisan schedule:work`
service.

Workspace stacks can disable both with:

```yaml
workspace:
  background_processes: false
```

## Vite and HMR

If `package.json` has a `dev` script and `vite` is detected, Serve starts a
Node container and injects a generated wrapper. The wrapper loads the project's
Vite config, overrides only the HMR/bind settings needed for containers, and
serves HMR over WSS at `https://vite.<slug>.localhost`. It writes the managed
Laravel `public/hot` file while running and removes it when stopped.

Custom Vite configs are honored. If a config cannot be wrapped, Serve prints a
diagnostic and leaves the user's config untouched; asset builds remain the
fallback.

## Standalone Node frontends

A Laravel API can be paired with any Node dev server in the same repository:
Nuxt, Next, SvelteKit, Remix, a custom server, and so on. For a monorepo layout,
set `node.directory` (for example `frontend` or `nuxt`) so the package manager,
lockfile and dev process use that directory. Without a setting, Serve looks for
a conventional `frontend/`, `client/`, `web/`, `app/`, `ui/` or `nuxt/`
directory when the project root has no dev server of its own.

A repository that contains only the Node frontend — the Laravel API lives in a
separate repository — can be its own Serve project instead: Serve detects a
root `package.json` with a dev-server script and plans a single-service stack
at `framework: node`. See [README](../README.md#node-only-frontends-as-their-own-project)
for the setup.

The package's `dev` script runs with the detected package manager, receives
`HOST=0.0.0.0` and `PORT`, and is proxied at its framework subdomain, for
example `https://nuxt.<slug>.localhost` or `https://next.<slug>.localhost`.
Its HMR WebSocket uses the same HTTPS origin, so no generated wrapper or
`public/hot` file is involved. The default port is `3000`; set `node.port` when
the framework listens elsewhere.

Vite at the project root keeps the Laravel-specific integration described
above. A root-level non-Vite dev server can be exposed explicitly:

```yaml
node:
  dev_server: node
```

Framework-specific API URLs belong in `env:`. For example:

```yaml
env:
  NUXT_API_BASE: http://web
  NUXT_PUBLIC_API_BASE: https://shop.localhost
```

## Useful commands

```bash
serve artisan about
serve artisan migrate          # explicit; never automatic
serve composer install
serve npm run build
serve db connect
```
