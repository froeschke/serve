# Networking and HTTPS

## Domains

Every environment gets exactly one app label under `.localhost`:

| Service | Domain |
| --- | --- |
| Application | `https://<slug>.localhost` |
| Mailpit | `https://<slug>-mail.localhost` |
| Vite/HMR | `https://<slug>-vite.localhost` |
| Node dev server/HMR | `https://<slug>-node.localhost` |
| S3/Floci | `https://<slug>-s3.localhost` |

Only single-label names are allowed. `shop.localhost` is valid;
`nested.shop.localhost` is rejected because a wildcard `*.localhost`
certificate covers one label. Serve never edits `/etc/hosts`, Windows hosts,
resolver configuration, or runs a DNS server.

`*.localhost` is reserved for loopback by RFC 6761 and resolves to `127.0.0.1`
or `::1` in modern browsers and resolvers. `serve doctor` checks Docker, ports
and certificate state; a client that does not resolve `.localhost` is outside
Serve's control and needs a client-specific workaround.

## Shared proxy

One global Traefik container owns the host HTTP/HTTPS ports (80/443 by default)
and joins the external `serve-proxy` network. Project services that need HTTP
join that network and carry explicit Traefik labels. Docker provider discovery
is disabled by default, so unrelated containers are never published.

Project stacks are separate Compose projects (`serve-<slug>-<hash>`). Stopping
one project leaves the proxy and other projects running. `serve down` does not
stop Traefik.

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
a `localhost`/`*.localhost` leaf certificate under Serve's data directory.
Traefik mounts only the leaf certificate and key; the CA private key is never
mounted into containers.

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
URLs (`https://<slug>-s3.localhost`).

Presigned URLs are generated from the endpoint the application sees, which is
the internal hostname. Browsers cannot resolve `floci`, so browser uploads or
downloads through presigned URLs can fail. This is a documented limitation;
server-side S3 operations work.
