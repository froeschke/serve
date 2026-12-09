# Laravel and Node frontend example

A Laravel API can have a separate Node frontend in any subdirectory. Nuxt is one
example; Next, SvelteKit, Remix or a custom dev server work the same way:

```yaml
# serve.yaml
version: 1
name: shop

node:
  directory: frontend          # or nuxt, client, web, ...
  package_manager: pnpm
  port: 3000                   # generic default
  # dev_server: node           # only needed to expose a root-level non-Vite server
```

```text
shop/
  artisan
  composer.json
  package.json                 # optional Laravel asset tooling
  frontend/
    package.json               # "dev": "nuxt dev", "next dev", ...
    pnpm-lock.yaml
```

Run:

```sh
serve up
serve open --service node
serve logs node
```

Serve starts the frontend dev script from the configured directory, proxies it
at its framework subdomain (for example `https://nuxt.shop.localhost` or
`https://next.shop.localhost`), and leaves the Laravel app at
`https://shop.localhost`. Vite at the Laravel project root keeps its own
`https://vite.shop.localhost` route and `public/hot` integration.

Set framework-specific API URLs through `env:`:

```yaml
env:
  NUXT_API_BASE: http://web
  NUXT_PUBLIC_API_BASE: https://shop.localhost
```

Because `HOST=0.0.0.0` and `PORT` are set automatically, frameworks that honor
those variables bind correctly inside the container. Use `node.port` for apps
that listen on another port, and `node.dev_server: node` when a root-level
package runs a non-Vite dev server.
