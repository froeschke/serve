# Serve workspaces

A Serve workspace is a real Git linked worktree with its own independent
environment. It is not a copy of the project. Each workspace has its own Compose
project, network, domain, database, Redis, Mailpit, Floci storage, queue workers,
scheduler, Vite/Node process and data volumes.

Use a workspace when a task should not disturb the primary checkout or its local
data, especially for parallel features or risky migrations.

## Create

Run from the primary checkout:

```sh
serve up
serve workspace create payments
```

By default `create`:

1. creates a sibling worktree;
2. creates branch `serve/payments` from the primary `HEAD`;
3. registers a unique environment and domain;
4. clones the primary's local database and uploads, and optionally S3 data;
5. runs `workspace.post_clone` hooks;
6. starts the stack.

The primary does not need to be running, but it must be registered by a previous
`serve up`. Uncommitted changes in the primary are never copied; commit or stash
them first if the workspace needs that code. Serve refuses to create a
workspace from another worktree; always start from the primary.

Useful flags:

```sh
serve workspace create payments --branch feature/payments
serve workspace create payments --from origin/main
serve workspace create payments --path ~/Sites
serve workspace create payments --source ~/projects/shop
serve workspace create payments --no-start
serve workspace create payments --empty
serve workspace create payments --detach
```

- `--branch` checks out an existing or new branch instead of `serve/<name>`.
- `--from` sets the base revision for a new branch.
- `--path` sets the base directory for the new worktree.
- `--source` chooses a registered environment to clone data from.
- `--no-start` registers the worktree but leaves the clone pending;
  `serve workspace up <name>` or `serve workspace resume <name>` finishes it.
- `--empty` skips cloning and starts with a blank local database.
- `--detach` creates a detached worktree at `--from`.

Check the result with:

```sh
serve workspace list
serve workspace status payments
serve workspace path payments
```

`serve workspace path` prints only the absolute path, suitable for scripts.

## Adopt an existing worktree

```sh
git worktree add -b feature/refunds ../shop-refunds HEAD
cd ../shop-refunds
serve up
```

A linked worktree is adopted automatically when exactly one registered primary
environment exists for the Git common directory. The first `serve up` clones
data once and records the source. If no primary is registered, run `serve up` in
the primary checkout first.

Prefer Serve-managed workspaces when possible; external worktrees work but
removal requires extra confirmation.

## Operate

All normal Serve commands work from inside a workspace. From the primary you can
target one workspace:

```sh
serve workspace up payments
serve workspace down payments
serve workspace exec payments -- php artisan migrate
serve workspace exec payments --no-tty -- php artisan test
serve workspace resume payments
serve workspace status payments --json
```

Service IDs and URLs are per workspace. `serve status --json` from inside the
worktree reports that workspace's own domain and containers.

## Isolation

Serve overrides inherited environment values for each workspace, including:

- `APP_URL`, `VITE_APP_URL`, `SESSION_DOMAIN=null` and a unique
  `SESSION_COOKIE`;
- `HOST`/`PORT` for a standalone Node dev server;
- `DB_*`, `DB_URL`/`DATABASE_URL`;
- `REDIS_*` and `REDIS_URL`;
- `MAIL_*` and the workspace Mailpit hostname;
- `AWS_*` and the workspace S3 bucket/hostname.

The primary's `APP_KEY` is copied only when the workspace does not have its own,
so cloned encrypted records remain readable. Other local secrets are generated
per workspace. Redis starts empty.

On a cloned database, Serve clears recognizable transient tables (`sessions`,
`cache`, `cache_locks`, `jobs`, `job_batches`, `failed_jobs`) in the target only.
Custom queue schemas should be handled by `workspace.post_clone`.

Queue workers and the scheduler do not start until the database restore and
post-clone hooks finish. `workspace.background_processes: false` disables both in
workspaces.

## Refresh

`refresh` is destructive to workspace data but leaves Git files and branches
untouched:

```sh
serve workspace refresh payments --yes
```

When the workspace is running, Serve first takes a `pre-refresh-<timestamp>`
database snapshot, then stops the stack, drops the workspace database, clears
uploads/S3/Redis, and clones again. It does not touch the primary checkout or
sibling workspaces. Confirm with the user before running it.

If a clone failed and the existing data is still useful, prefer
`serve workspace resume <name>` over refresh.

## Remove and data retention

```sh
serve workspace remove payments
serve workspace remove payments --delete-worktree
serve workspace remove payments --purge --yes
serve workspace remove payments --delete-worktree --force
```

`remove` stops the stack and unregisters the workspace. The worktree and volumes
are preserved by default, so local work is not lost. A tombstone record is kept
when data is preserved so orchestration state is not silently orphaned.

- `--delete-worktree` deletes the Git worktree checkout.
- `--purge` deletes named data volumes; it requires `--yes`.
- `--force` bypasses the dirty/untracked/ignored-file check when deleting a
  worktree. It can discard local work.
- Externally created worktrees require `--yes` with `--delete-worktree`.
- Removing a workspace never deletes its branch, the primary checkout, or
  sibling workspaces.

Do not run `git worktree remove --force` or delete a worktree directory behind
Serve's back. Serve needs the registry and Git metadata to stay consistent.

## Recovery rules

- Clone failed: fix the provider error, then `serve workspace resume <name>`.
- Clone cannot be resumed and data may be discarded:
  `serve workspace refresh <name> --yes`.
- Dirty worktree blocks removal: commit or stash, then retry. Do not default to
  `--force`.
- Primary must be removed but workspaces still reference it: remove the
  workspaces first. `serve destroy` refuses otherwise.
- Primary has uncommitted changes needed by a new workspace: commit or stash
  first; Serve never copies them.

## Agent checklist

Before creating:

```sh
git status --short
serve workspace list --json
```

Before removing, refreshing or force-deleting:

```sh
serve workspace status <name> --json
git -C "$(serve workspace path <name>)" status --short
```

Ask the user before `--purge`, `--delete-worktree`, `--force` or `refresh`.
Ordinary `serve workspace remove <name>` keeps the checkout and data and is
recoverable.
