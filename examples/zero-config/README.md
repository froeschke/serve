# Zero-config Laravel fixture

This directory shows the only project files a conventional Laravel app needs:

- `artisan`
- `composer.json` with `laravel/framework`
- `.env.example` (optional; copied to `.env` when `.env` is absent)
- `public/index.php`

Run from the fixture:

```bash
serve up
serve artisan migrate
serve status --json
serve down
```

No `serve.yaml` is required. Serve detects the PHP constraint, database, Redis,
queue/scheduler, Node/Vite, Mailpit and optional S3 from project files.

The actual fixture files are intentionally omitted so Serve's integration tests
can create disposable copies. See `integration/` for reproducible test setup.
