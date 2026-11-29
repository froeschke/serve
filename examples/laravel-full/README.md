# Full Laravel stack example

```yaml
# serve.yaml
version: 1
name: shop

services:
  database:
    driver: postgres
    version: "17"
  redis:
    enabled: true
  mailpit:
    enabled: true
  floci:
    enabled: true
    bucket: shop-local
  queue:
    enabled: true
    workers: 1
  scheduler:
    enabled: true

workspace:
  clone_data: true
  clone_uploads: true
  clone_s3: true
  post_clone:
    - php artisan migrate --force
  path: ~/Sites

compose:
  files:
    - compose.serve.yaml
```

```yaml
# compose.serve.yaml
services:
  php:
    environment:
      FEATURE_FLAG: "true"
  web:
    environment:
      NGINX_ENTRYPOINT_WORKER_PROCESSES_AUTOTUNE: "1"
```

`compose.serve.yaml` is applied after Serve's generated file. Use Compose
override semantics rather than editing generated files under Serve's data
directory.

`post_clone` runs once after the first workspace clone, before queue workers and
the scheduler start.
