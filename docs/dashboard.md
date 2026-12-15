# Dashboard

Serve includes a read-only dashboard for all registered environments. It is
started automatically whenever the global proxy starts and is stopped by
`serve proxy stop`.

URL: `https://localhost`

`serve dashboard` ensures the proxy and managed dashboard are running, then
prints the URL. Use `--open` to open it in the browser.

The dashboard runs internally on loopback and is routed through Traefik, so no
port is needed in the address. It does not start, stop or modify projects.

The page refreshes every 15 seconds and shows:

- projects grouped by repository, with every primary checkout and workspace;
- local project group membership and linked group workspace badges;
- running, stopped or incomplete status;
- app, Mailpit, Vite or Node dev server, and S3 URLs;
- a running Cloudflare quick tunnel, its public URL and tunnel container state;
- branch, clone status and source environment;
- planned services with container state, health and image;
- the shared proxy state and Docker availability.

Use the filter box to narrow environments by project, branch or path. Press `/`
to focus the filter.

## JSON API

`GET https://localhost/api/projects` returns the same data as JSON:

```json
{
  "generatedAt": "2026-11-29T16:19:40Z",
  "proxy": { "running": true, "healthy": true, "httpsPort": 443 },
  "projects": [
    {
      "id": "serve-shop-a1b2c3",
      "name": "shop",
      "repositoryId": "repo-shop",
      "repositoryName": "shop",
      "domain": "shop.localhost",
      "status": "running",
      "primary": true,
      "urls": {
        "app": "https://shop.localhost",
        "tunnel": "https://demo-words.trycloudflare.com"
      },
      "tunnel": { "running": true, "url": "https://demo-words.trycloudflare.com" },
      "services": [
        { "id": "php", "state": "running", "health": "healthy", "running": true },
        { "id": "tunnel", "state": "running", "running": true }
      ]
    },
    {
      "id": "serve-shop-payments-c3d4e5",
      "name": "payments",
      "repositoryId": "repo-shop",
      "repositoryName": "shop",
      "domain": "shop-payments.localhost",
      "status": "running",
      "primary": false,
      "workspaceId": "payments",
      "branch": "serve/payments",
      "cloneStatus": "complete"
    }
  ]
}
```

`GET https://localhost/healthz` returns `ok`.
