# Networking and HTTPS

## Domains

Every environment gets exactly one app label under `.localhost`:

| Service | Domain |
| --- | --- |
| Application | `https://<slug>.localhost` |
| Mailpit | `https://mail.<slug>.localhost` |
| Vite/HMR | `https://vite.<slug>.localhost` |
| Node dev server/HMR | `https://<framework>.<slug>.localhost` (for example `nuxt`, `next`, `sveltekit`; `node` when unknown) |
| S3/Floci | `https://s3.<slug>.localhost` |
| Cloudflare quick tunnel | on demand, runtime `https://<random>.trycloudflare.com` |

Service hosts are nested under the project's single-label domain. The
application itself stays at `<slug>.localhost`; `routing.domain` and
`routing.additional_domains` still describe single-label project names. Serve
never edits `/etc/hosts`, Windows hosts, resolver configuration, or runs a DNS
server.

`.localhost` and names below it are reserved for loopback by RFC 6761 and
resolve to `127.0.0.1` or `::1` in modern browsers and resolvers. `serve
doctor` checks Docker, ports and certificate state; a client that does not
resolve nested `.localhost` names is outside Serve's control and needs a
client-specific workaround such as `curl --resolve`.

## Cloudflare quick tunnels

Quick tunnels are on demand and need no configuration:

```sh
serve up
serve tunnel            # primary application service (web)
serve tunnel mailpit    # any service with an HTTP port
serve tunnel stop       # stop only the tunnel
```

Serve writes a `tunnel.compose.yaml` overlay beside the generated Compose file
and starts a pinned `cloudflare/cloudflared` container with the `tunnel` Compose
profile. The default target is the service behind the primary application route
(`web:80`). Other services use their proxy port or known HTTP port. Database,
Redis, queue and scheduler services are rejected because they are not HTTP.

Cloudflare assigns a random `https://<words>.trycloudflare.com` hostname, which
Serve reads from the tunnel logs. The hostname changes whenever the tunnel
container is created. `serve tunnel` waits briefly and prints the URL;
`serve tunnel stop` stops only that container and leaves the application stack
running; `serve logs tunnel` prints the cloudflared log.

The profile keeps the tunnel out of `serve up` while preserving it across
re-runs, and `serve down` removes it with the stack. Only the chosen service is
tunnelled. The tunnel bypasses Traefik and terminates TLS at Cloudflare, so the
origin request arrives over HTTP with Cloudflare's forwarded headers. Framework
absolute-URL generation may need trusted-proxy configuration. Quick tunnels are
ephemeral, have no uptime guarantee, and are reachable by anyone who learns the
URL.

## Shared proxy

One global Traefik container owns the host HTTP/HTTPS ports (80/443 by default)
and joins the external `serve-proxy` network. Project services that need HTTP
join that network and carry explicit Traefik labels. Docker provider discovery
is disabled by default, so unrelated containers are never published.

Project stacks are separate Compose projects (`serve-<slug>-<hash>`). Stopping
one project leaves the proxy and other projects running. `serve down` does not
stop Traefik.

Routed services join `serve-proxy` after Compose starts, using project-scoped
aliases such as `serve-shop-abc123-web`. Compose itself only attaches services
to their private project network: Compose always registers a service's generic
name (`php`, `web`, `node`, ...) as a network alias, which would collide on a
shared network. Internal names therefore stay project-local, while `serve up`
reconciles network attachments (including removing stale attachments from
older Serve layouts) without deleting containers or volumes.

HTTP requests redirect to HTTPS. Non-HTTP services are not published to the
host by default:

- PostgreSQL/MySQL/MariaDB and Redis are internal only.
- SMTP `1025` is internal; Mailpit's UI is proxied over HTTPS.
- Floci `4566` is internal; a public HTTPS route exists for object URLs, but
  presigned URLs may still use the internal endpoint (see below).

`services.database.expose_port: true` binds a random or configured host port
on `127.0.0.1` only.

## Certificates

Serve prefers `mkcert` when installed. Otherwise it creates its own local CA and
a leaf certificate covering `localhost`, `*.localhost` and one wildcard per
registered project (`*.<slug>.localhost`) under Serve's data directory. Adding
a project regenerates the leaf with its wildcard so nested service hosts keep a
valid certificate. Traefik mounts only the leaf certificate and key; the CA
private key is never mounted into containers.

Install trust once:

```bash
serve certs status
serve certs trust        # may prompt for an administrator password
serve certs renew
```

If the CA is not trusted, HTTPS works at the TLS level but browsers show a
warning. Serve prints the exact command instead of changing trust silently.

## S3 URLs

Floci is reachable inside Docker at `http://floci:4566`. Laravel is configured
with `AWS_ENDPOINT` for server-side requests and `AWS_URL` for public object
URLs (`https://s3.<slug>.localhost`).

Presigned URLs are generated from the endpoint the application sees, which is
the internal hostname. Browsers cannot resolve `floci`, so browser uploads or
downloads through presigned URLs can fail. This is a documented limitation;
server-side S3 operations work.
