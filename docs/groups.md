# Project groups

Groups connect related projects so they start together and can be developed in
matching workspaces. Groups exist only in Serve's local registry. Membership is
not written to `serve.yaml`, Git, or any remote service.

```sh
serve group create acme ~/projects/api ~/projects/web
serve group add acme ~/projects/admin
serve group show acme
serve group list
serve group remove acme ~/projects/admin
serve group delete acme
```

A project can belong to one group. Removing a member or deleting a group only
changes group metadata; it never removes projects, worktrees, environments, or
data.

## Starting a group

Running `serve up` in a grouped primary project starts every primary project in
the group. Serve attempts all members and reports each URL or failure. A failed
member does not stop the others from starting; the command exits nonzero if any
member failed. Already-running peers are left running.

`serve restart` restarts the target and ensures its peers are running.
`serve down` and `serve workspace down` stop only the named project.

## Group workspaces

Creating a workspace from any member of a group creates the same workspace in
every member:

```sh
cd ~/projects/api
serve workspace create payments
```

Serve first checks that every member is a Git primary checkout, the workspace
name is unused in every member, and the target paths are free. It then creates
the worktrees and branches, registers the linked environments, and starts them.
If worktree creation fails, worktrees and registrations created by that attempt
are rolled back.

Starting or resuming a group workspace starts the corresponding workspace in
every current member. It does not start the primary checkouts. A member added
to the group later does not automatically receive existing group workspaces;
starting one while the new member lacks it reports the missing workspace.

Each member still owns its own Compose stack, domain, database, volumes, and
data clone. By default every workspace clones local data from its own project's
primary. `--source` is rejected for group workspaces. `--branch`, `--from`,
`--detach`, `--empty`, and `--no-start` apply to every member. `--path` is
treated as a parent directory and each member checkout is named
`<repo>-<workspace>` beneath it.

Removing one member's worktree leaves the other members intact. Subsequent group
starts report the missing member instead of substituting a primary checkout.
Removing a project from its group detaches its group workspaces, making them
ordinary standalone workspaces. Deleting the group does the same for all of its
workspaces without deleting files or data.
