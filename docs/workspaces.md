# Workspaces

Workspaces are native Git linked worktrees, not copies. A repository has one
primary environment and zero or more workspaces. When the project belongs to a
local project group, creating a workspace also creates and links matching
workspaces in the other group members; see [Project groups](groups.md). Each workspace has its own
Compose project, network, domains, database, Redis, Mailpit, Floci storage, queue
workers, scheduler, Vite process and data volumes.

## Create

```bash
cd ~/projects/shop
serve up
serve workspace create payments
```

By default this:

1. creates the worktree at a sibling path;
2. creates branch `serve/payments` from the primary `HEAD`;
3. registers a unique environment and domain;
4. clones the primary's local database, uploaded files and optionally S3 data;
5. runs `workspace.post_clone` hooks;
6. starts the stack.

Useful flags:

```bash
serve workspace create payments --branch feature/payments
serve workspace create payments --from origin/main
serve workspace create payments --path ~/Sites/shop-payments
serve workspace create payments --source ~/projects/shop
serve workspace create payments --no-start
serve workspace create payments --empty
serve workspace create payments --detach
```

`--no-start` creates and registers the worktree but leaves the clone pending;
`serve workspace up payments` or `serve workspace resume payments` finishes it.
`--empty` skips cloning and starts with a blank local database.

Uncommitted changes in the primary are never copied. Commit or stash them first
if the workspace needs that code.

## Adopt an existing worktree

```bash
git worktree add -b feature/refunds ../shop-refunds HEAD
cd ../shop-refunds
serve up
```

A linked worktree is adopted automatically when exactly one registered primary
environment exists for the Git common directory. The first `serve up` clones
data once and records the source. If no primary is registered, run `serve up` in
the primary checkout first.

## Commands

```bash
serve workspace list
serve workspace status payments
serve workspace path payments       # absolute path only
serve workspace up payments
serve workspace down payments
serve workspace exec payments -- php artisan migrate
serve workspace resume payments
serve workspace refresh payments --yes
serve workspace remove payments [--delete-worktree] [--purge] [--yes]
```

`serve workspace path` is suitable for scripts. All normal Serve commands work
from inside any workspace.

## Isolation

Serve overrides inherited environment values for each workspace, including:

- `APP_URL`, `VITE_APP_URL` and `SESSION_DOMAIN=null` plus a unique
  `SESSION_COOKIE`;
- `HOST`/`PORT` for a standalone Node dev server;
- `DB_*`, `DB_URL`/`DATABASE_URL`;
- `REDIS_*` and `REDIS_URL`;
- `MAIL_*` and the workspace Mailpit hostname;
- `AWS_*` and the workspace S3 bucket/hostname.

The primary's `APP_KEY` is copied into a workspace only when the workspace does
not have its own. This keeps cloned encrypted records readable. Other local
secrets are generated per workspace.

Queue workers and the scheduler do not start until the database restore and
post-clone hooks finish. On a cloned database, Serve clears recognizable
transient tables (`sessions`, `cache`, `cache_locks`, `jobs`, `job_batches`,
`failed_jobs`) in the target only. Redis starts empty. Custom queue schemas
should be handled by `workspace.post_clone`.

A refresh is destructive to workspace data but leaves Git files and branches
untouched. Serve takes a `pre-refresh-<timestamp>` database snapshot when the
workspace is running, then stops the stack, drops the workspace database, clears
uploads/S3/Redis, and clones again.

## Remove and data retention

`serve workspace remove` stops the stack and unregisters the workspace. The
worktree and volumes are preserved by default, so local work is not lost.
`--delete-worktree` deletes the checkout and refuses dirty, untracked, or ignored
files unless `--force` is passed.

- `--delete-worktree` deletes the Git worktree checkout.
- `--purge` deletes named data volumes; it requires `--yes`.
- Externally created worktrees require `--yes` with `--delete-worktree`.
- Removing a workspace never deletes its branch, the primary checkout, or
  sibling workspaces.

A removed workspace keeps a tombstone record when its data is preserved, so
orchestration state is not silently orphaned.
