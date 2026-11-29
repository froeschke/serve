# Services

## Database

The database is selected from `.env` (`DB_CONNECTION`, `DB_URL` or
`DATABASE_URL`) or `services.database.driver`.

| Driver | Image family | Runtime |
| --- | --- | --- |
| `sqlite` | none | project file at `DB_DATABASE` |
| `postgres` | pinned `postgres:<version>-trixie` | `DB_HOST=db`, generated user/password |
| `mysql` | pinned `mysql:<version>` | `DB_HOST=db`, generated user/password |
| `mariadb` | pinned `mariadb:<version>` | `DB_HOST=db`, generated user/password |

PostgreSQL can run with [pgvector](https://github.com/pgvector/pgvector) for
vector columns and similarity search. Set `services.database.pgvector: true`,
or leave it on `auto` and Serve enables it when `composer.json` or
`composer.lock` requires `pgvector/pgvector`. The database then uses a pinned
`pgvector/pgvector:0.8.7-pg<major>-trixie` image, and `serve up` creates the
`vector` extension in the application database. Fresh volumes get the
extension from the image's init hook; existing volumes are upgraded in place
without losing data.

Credentials are generated once per environment, stored with mode `0600`, and
reused. Routine `up`, `restart` and `down` never rotate them or delete the
volume. SQLite files are created only when absent.

A non-local database host is not silently replaced. Set
`services.database.driver` explicitly or pass `--allow-remote`.

`serve db connect` opens `psql`, `mysql` or `mariadb` in the database container.
SQLite users can inspect the file directly or use
`serve exec -- php artisan tinker`.

## Redis

Redis starts when Laravel uses it for queue, cache, sessions or broadcasting:
`QUEUE_CONNECTION`, `CACHE_STORE`/`CACHE_DRIVER`, `SESSION_DRIVER`,
`BROADCAST_CONNECTION`, or an explicit `services.redis.enabled: true`. It has a
per-environment volume and is internal to the project network. `REDIS_HOST` is
always `redis`; workspace data starts empty.

## Mailpit

Mailpit is enabled by default. It provides SMTP on internal port `1025` and a
UI proxied at `https://<slug>-mail.localhost`. Serve injects SMTP settings into
the runtime environment without rewriting the project `.env`:

```dotenv
MAIL_MAILER=smtp
MAIL_HOST=mailpit
MAIL_PORT=1025
MAIL_USERNAME=
MAIL_PASSWORD=
MAIL_ENCRYPTION=null
MAIL_SCHEME=null
```

Each environment has an independent Mailpit database; mail is never shared
between primary and workspaces. Disable with `services.mailpit.enabled: false`.

## Floci (S3)

Floci is a local S3 emulator. Enable with `services.floci.enabled: true` or
`auto` when Laravel uses S3. It runs on the private project network with
persistent per-environment storage. A one-shot `floci-init` service creates the
bucket idempotently.

Injected settings:

```dotenv
AWS_ACCESS_KEY_ID=test
AWS_SECRET_ACCESS_KEY=test
AWS_DEFAULT_REGION=us-east-1
AWS_BUCKET=<slug>-local
AWS_ENDPOINT=http://floci:4566
AWS_ENDPOINT_URL=http://floci:4566
AWS_USE_PATH_STYLE_ENDPOINT=true
AWS_URL=https://<slug>-s3.localhost
```

`AWS_URL` lets server-rendered plain object URLs reach the emulator through
Traefik. Presigned URLs are generated with the internal endpoint and may not be
reachable from a browser; see `docs/networking.md`. Real AWS credentials are
never forwarded to Floci.

## Cloudflare quick tunnel

`serve tunnel [service]` starts an on-demand `tunnel` service using a pinned
`cloudflare/cloudflared` image. It joins the private project network and runs
`cloudflared tunnel --no-autoupdate --url http://<service>:<port>`. With no
service argument, Serve selects the primary application service (`web:80`).
The resulting `*.trycloudflare.com` hostname is assigned at runtime and read
from the container log.

The tunnel is defined in a `tunnel.compose.yaml` overlay with the `tunnel`
Compose profile. It has no persistent data volume, no health check and no
authentication. `serve tunnel stop` stops only the tunnel container, while
`serve down` removes it with the rest of the stack; re-running `serve up` keeps
it running.

## Queue and scheduler

Queue workers use the PHP image and the same code mount but independent
containers. Workers are created only for asynchronous connections. The scheduler
runs `php artisan schedule:work`, one instance per environment.

`workspace.background_processes: false` disables both in workspaces.

## Snapshots

```bash
serve snapshot create before-upgrade
serve snapshot list
serve snapshot restore before-upgrade
serve snapshot delete before-upgrade
```

Snapshots are gzipped dumps of the managed database under Serve's snapshot
directory. SQLite snapshots copy the database file. Snapshots contain
application data and are stored mode `0600`; they are not encrypted by Serve.
