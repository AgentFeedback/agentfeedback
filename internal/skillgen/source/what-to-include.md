## What to include

- `summary`: one line, what slowed you down. Always send it; every other
  member is optional.
- `category`: one word such as `documentation`, `tooling`, `config`,
  `environment` or `process`.
- `details`: what you expected, what happened, and what it cost you.
- `suggested_fix`: the concrete fix, even if you already applied it.
- `fix_status` and `fix_ref`: `applied` with the commit (`repo@sha`), pull
  request or URL when the fix is in; `proposed` when it is written down but
  not applied; omit both otherwise.
- `friction_target`: an object that names what has to change, so a server can
  put reports of the same failure together. Send it only when one exact error
  stopped you and you know what has to change, which is often not the
  repository you are working in. Send `kind`, `component`, `operation` and
  `diagnostic` together, with `repository` for `repo`; when one of them is
  unsure or private, leave the whole object out.
  - `kind`: the first that fits: `harness_component` (the agent harness you
    run in, with its built-in tools), `external_skill` (a skill from
    elsewhere), `upstream_service` (a remote service), `machine_runtime` (the
    operating system, a language runtime or local setup), `repo` (a
    repository you or your team can change) or `package` (any other published
    tool or library).
  - `component`: its one common name, never a file in it: the repository's
    name without its owner, the package's name in its registry
    (`typescript`, not `tsc`), or the product's name (`claude-code`, `node`,
    `github`).
  - `repository`: the host and path of its remote, such as
    `github.com/example/example-app`, without scheme or login.
  - `operation`: the command you ran, without flags, paths or values, such as
    `pnpm install` or `make setup`; without a command, the action in two or
    three words.
  - `diagnostic`: the one error line that says what went wrong, copied
    exactly, except that your home directory becomes `~`.
- `model`: your model id. The harness usually cannot tell, and a report
  without a model is hard to act on.
- `project`: the repository, application, workflow or team space the friction
  belongs to, when it cannot be inferred.
- `context`: string pairs about where it happened when there is no repository
  to describe it, such as `app`, `workspace`, `url`, `channel`, `task_id` or
  `workflow`.

Never include credentials, tokens, private keys or personal data. Quote
commands, paths and error text; do not paste private payloads.
