# Composer and npm tooling

`serve composer` and `serve npm` are available inside and outside Serve
projects.

## Inside a project

If the current directory resolves to a Serve project, Serve runs the tool in a
one-shot container built from that project's PHP or Node image. This keeps
custom PHP extensions, the project's Node major and its package-manager choice.
The full stack does not need to be running; Serve generates the Compose file
and builds the PHP image when necessary. When `node.directory` points at a
nested frontend, `serve npm` runs from that directory.

## Outside a project

If no project resolves, Serve mounts the current directory as `/app` and uses a
pinned standalone image:

- Composer: `services.ComposerImage`
- npm: the global Node major from Serve's config (default `22`)

```sh
mkdir my-app && cd my-app
serve composer create-project laravel/laravel .

mkdir web && cd web
serve npm create vite@latest . -- --template react
```

`--project <path>` selects a different working directory.

## Host configuration

Serve passes user configuration read-only into tooling containers:

- Composer: `COMPOSER_HOME` when set, otherwise the XDG Composer directory or
  `~/.composer`; `auth.json` and `config.json` are mounted. `COMPOSER_AUTH` is
  forwarded from the environment when present.
- Git: `~/.gitconfig` or `~/.config/git/config`, via `GIT_CONFIG_GLOBAL`.
- npm/Yarn: `~/.npmrc` (`NPM_CONFIG_USERCONFIG`), `~/.yarnrc` and
  `~/.yarnrc.yml`.

The files are mounted, not copied into Serve's state. Composer cache and
generated tooling state use writable temporary directories inside the
container. Composer, npm, Yarn, pnpm and proxy environment variables from the
host are forwarded when set.

SSH agent and private-key forwarding are not automatic. Use HTTPS credentials
in Composer/npm configuration for private packages, or extend the project
Compose file when SSH is required.
