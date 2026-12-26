# Operate AgentFeedback

Run AgentFeedback on one machine with no server, or run a server for several machines; back up, upgrade and migrate.
One binary and one SQLite file; a server adds one API key.
Every step is a command an agent can run.

| Section | Read when |
|---|---|
| [Local mode (no server)](#local-mode-no-server) | You use AgentFeedback on one machine: the data directory, the file inbox, the web UI, what differs from a server |
| [Run locally](#run-locally) | You want a server in Docker on this machine |
| [Bare binary (no Docker)](#bare-binary-no-docker) | You run the server as a plain process or a service |
| [Canonical issues](#canonical-issues) | A pointer to [issues.md](issues.md), for ranking or remediating retained issues on a hosted server that offers them |
| [Wire the harnesses](#wire-the-harnesses) | A pointer to [harnesses.md](harnesses.md), for installing, checking or removing the skill, hooks, rule section or MCP entry in a harness |
| [Build from source](#build-from-source) | You build the binary or the Nix package yourself |
| [Deploy to a host](#deploy-to-a-host) | You put the server on another machine |
| [Authenticate a client](#authenticate-a-client) | You give a client the key of a server: pasted, by device login, by self-enrolment or by an enrolment token |
| [Configuration](#configuration) | You need a server or client setting, its default and where it is read from |
| [Backups](#backups) | You back the database up |
| [Restore and migration](#restore-and-migration) | You restore a backup, import an export or move to another server |
| [Upgrading and downgrading](#upgrading-and-downgrading) | You change the version a machine runs |
| [Key rotation](#key-rotation) | You replace the API key |
| [Retention](#retention) | You purge old rows; the server deletes nothing by itself |
| [Monitoring](#monitoring) | You watch a running server |
| [Uninstall](#uninstall) | You remove the skills, the wiring or the service |

## Authenticate a client

Keep authentication separate from harness wiring.
Select exactly one key source: `--key-from-stdin` (paste an existing key), `--login EMAIL` (email device login), `--agent` (self-enrolment), or `--enrol-token-from-stdin` (an enrolment token).
For each, use `agentfeedback init --server URL` with the selected flag and `--harnesses none --yes --json`.
`cloud` still means `https://api.agentfeedback.dev`.
Then wire separately with `agentfeedback init --harnesses HARNESS --yes --json`.

The human types keys or tokens privately on stdin and completes email confirmation themselves; never put secrets in argv, chat, logs or shell traces.
See [the hidden terminal prompt](../AGENT-INSTALL.md#step-22-authenticate-without-exposing-the-key).
Email, agent and token routes must be advertised by the server's capabilities; OSS supports paste only.
If interactive discovery fails, the menu still offers paste; explicit hosted methods fail rather than guess.
Unsupported methods exit 2.
Device polling honors the advertised interval; codes, keys and verification URLs are not printed.
Agent enrolment prints its claim URL once with its deadline and reduced-attribution notice; treat that URL as private and never log it.

Existing configuration is not automatically replaced.
To explicitly refresh a configured machine's key through email, run `agentfeedback login --email EMAIL --server cloud --json` (or a server URL).
`login` also accepts an interactive email when `--email` is omitted.
The key is saved through the existing `0600` config writer, not a browser session.
`doctor --init` remains the paste-key configuration path; `doctor --init --url cloud --key-from-stdin` saves the hosted service URL, just like `install --server cloud` and `migrate --to cloud`.
Hosted credentials are saved before harness selection and wiring.
If either later step fails, fix that setup problem and rerun `init` without an authentication flag; do not consume another enrolment token.
Unset `AGENT_FEEDBACK_API_KEY` before acquiring hosted credentials.
A claim URL in either successful or failed output is private; do not paste it into agent chat or retain it in session transcripts.
Authentication does not change feature-target or session collection policy.


## Run locally

A server on this machine, for trying the HTTP API or serving other machines; reporting from this machine alone needs none ([Local mode](#local-mode-no-server)).
Needs Docker with Compose.
From the repository root:

```bash
cd infra/agentfeedback
test -e .env || (umask 077 && printf 'API_KEY=%s\n' "$(openssl rand -hex 32)" > .env)   # keeps an existing key
docker compose up -d --build --wait
curl --fail --silent --show-error --retry 60 --retry-all-errors --retry-delay 1 http://127.0.0.1:8090/ready
```

The service listens on `127.0.0.1:8090` and stores its database in the named volume `agentfeedback-data` (`/data/agentfeedback.db` in the container).
First request:

```bash
export AGENT_FEEDBACK_URL=http://127.0.0.1:8090
export AGENT_FEEDBACK_API_KEY=$(sed -n 's/^API_KEY=//p' .env)
curl -sS -H "Authorization: Bearer $AGENT_FEEDBACK_API_KEY" -H 'Content-Type: application/json' \
  -d '{"kind":"friction","summary":"local smoke test","payload":{"category":"test"}}' \
  "$AGENT_FEEDBACK_URL/api/v1/submissions"
curl -sS -H "Authorization: Bearer $AGENT_FEEDBACK_API_KEY" "$AGENT_FEEDBACK_URL/api/v1/submissions?limit=5"
```

The service answers the v1 contract, [openapi.yaml](openapi.yaml); `E2E_API_KEY="$AGENT_FEEDBACK_API_KEY" bash scripts/e2e.sh "$AGENT_FEEDBACK_URL"` from the repository root runs the whole contract suite against it (it creates rows).

Tear down with `docker compose down -v` (deletes the database volume; `.env` stays).

Without Docker: `go build -o bin/agentfeedback ./cmd/agentfeedback && API_KEY=dev bin/agentfeedback serve`.
It listens on `127.0.0.1:8090` with the database in the data directory, `${XDG_DATA_HOME:-~/.local/share}/agentfeedback/agentfeedback.db`.

## Local mode (no server)

```bash
agentfeedback doctor                             # mode: local and the database path
agentfeedback submit friction --summary "local smoke test"
agentfeedback list
```

With no `url` in the config file and no `AGENT_FEEDBACK_URL`, the base submission and processing commands work in-process against `${XDG_DATA_HOME:-~/.local/share}/agentfeedback/agentfeedback.db`, with no server running; `agentfeedback doctor` prints `mode: local` and the database path.
`--local` forces local mode and `--server URL` targets a server for one invocation; a configured `url` is never ignored without `--local`.
`backup <dest.db>` and `import` default to the same file, and `serve` started later on the same machine serves the same database, so the machine keeps one queue.
Several processes may use the database at once (SQLite in WAL mode: commands, hooks, `ui`, a local `serve`); keep the data directory on a local filesystem, never on a network share, where SQLite's locking does not hold.

For `submit`, mode flags work before or after the kind, including custom kinds and both review forms: `submit --local friction --summary "..."` and `submit friction --local --summary "..."` select the same destination.
`--server URL` and `--server=URL` work in either position.
Repeated options keep command-line order (the last value wins); effective `--local` and `--server` together remain an error.
Kind-specific flags stay after the kind, and `--` ends option parsing.

A local write that fails (the database busy past its 5 s timeout, a full disk) is spooled like a failed send to a server: outcome `spooled`, exit 0, and the next command that runs the start-up pass ([File inbox](#file-inbox) lists them) delivers it, before its own work, as do `agentfeedback flush` and `submit review --sweep`.
When the spool cannot be written either, the body is echoed on stderr and the command exits 1.
`submit` spools the same way, with one stderr line naming the cause, when the local database does not open because it is busy or locked past the busy timeout (reason `local_database_busy`) or was written by a newer binary (reason `local_database_newer`: upgrade this binary and the next command that runs the start-up pass delivers it).
Any other open failure (a database without the AgentFeedback stamp, an unwritable data directory) is an `error` outcome with the body echoed on stderr, and the read commands report every open failure.
Every spool entry records the destination it was written for, the server URL or `local`: `flush` sends an entry only to that destination and leaves the others in place, naming each with the command that sends it (`flush --server URL`, or `flush --local`), so a `url` that changes never carries pending reports to the new server and local reports never reach a server.

### Local mode or a server: what differs

The base client commands, `init` and `install` work in both modes; the skill, the rule, the hooks and the triage skill they wire are the same, and the stdio MCP entry differs only in its argument (`mcp`, or `mcp --server <URL>`).
What differs, with the section that holds the detail:

- **Where the reports are**: the data-directory database, or the server.
  When `init` or `doctor --init` writes a new server, they name the local reports and the `migrate --local --to <URL> --to-key-from-stdin` command that copies them ([Restore and migration](#restore-and-migration)); nothing copies reports back from a server on its own.
- **Session state** (`sessions`) stays in the data-directory database in both modes.
  [`sessions push`](sessions.md#push), run manually or by the automatic sweep, sends eligible, scrubbed transcripts to a server whose organisation enables processing; local digest and push watermarks remain separate.
- **The file inbox** is delivered by local-mode commands only, and with a server by `agentfeedback ingest` alone ([File inbox](#file-inbox)).
- **Delivering the spool**: with a server the end-of-turn hook sends due submissions; in local mode the hooks send nothing and the next command that runs the start-up pass delivers them (see the spool paragraphs above).
- **MCP**: both modes serve the same tools, the session tools included; with a server `mcp` relays the server's tools.
  No MCP call is spooled in either mode ([MCP and discovery](#mcp-and-discovery)).
- **Canonical issues** require the selected backend to advertise the operation; local mode and the bundled self-hosted server do not implement issue aggregation ([Canonical issues](issues.md)).
- **No binary**: a harness or chat app that cannot run the binary files to a server (its `/mcp`, `/skill?format=prompt` or the HTTP recipes), or drops a file into the inbox, which the binary delivers later on that machine.

### Data directory

`${XDG_DATA_HOME:-~/.local/share}/agentfeedback/` holds everything that is the only copy of a report:

| Path | What |
|---|---|
| `agentfeedback.db` (+ `-wal`, `-shm`) | the local-mode database, also the default of `serve`, `backup` and `import`; in both modes it also holds the session watermarks of `agentfeedback sessions` (tables `sessions_seen` and `triage_state`, see [sessions.md](sessions.md)) |
| `spool/` | submissions waiting to be delivered, one `af1-*.json` file each with its destination |
| `rejected/` | submissions the destination refused for good (kept 30 days) |
| `inbox/` | envelope files written by an agent that cannot run the binary, one `*.json` each (see below) |
| `inbox/done/` | inbox files filed, renamed `<id>-<name>` |
| `inbox/rejected/` | inbox files refused, each with a `<name>.reason` beside it |

The client creates the directory `0700` and the database files `0600` (SQLite gives `-wal` and `-shm` the database file's mode).
A directory or file that already exists keeps its mode: `agentfeedback doctor` reports every path other users can reach with the `chmod` to run, and changes nothing.
The cache directory, `${XDG_CACHE_HOME:-~/.cache}/agentfeedback/`, holds nothing that is the only copy of a report: the client log (`log/client.jsonl`), the hooks' per-session counters (`sessions/`) and last-run records (`hooks/`), the `filed/` markers and `digest/` output; a spool left there by a version before 4.0 is reported by `doctor` and is not read any more.

The same layout applies on every operating system, macOS and Windows included: with `XDG_DATA_HOME`, `XDG_CONFIG_HOME` and `XDG_CACHE_HOME` unset (or not absolute), the directories are `.local/share/agentfeedback`, `.config/agentfeedback` and `.cache/agentfeedback` under the home directory.
On Windows that is `%USERPROFILE%\.local\share\agentfeedback\agentfeedback.db` for the database and `%USERPROFILE%\.config\agentfeedback\config.toml` for the config file; `agentfeedback doctor` prints both.
Owner-only modes are not set or checked on Windows.

### File inbox

An agent that cannot run the binary writes one envelope, a JSON object as `POST /api/v1/submissions` takes it, into `inbox/<name>.json` under the data directory; the recipe is in the skill.
In local mode a command that reads or writes the queue delivers the inbox at its start, after the due spool entries, and prints nothing about it: `submit`, `list`, `get`, `stats`, `issues`, `done`, `undo`, `redact`, `rekind`, `export`, `digest`, `migrate`, `ui`, `mcp` and the check `init` runs.
A `submit` that stops before it sends, such as `--dry-run`, delivers nothing.
`flush` and `submit review --sweep` deliver both as their own work, and `ingest` the inbox alone.
`doctor`, `sessions`, the hooks, `serve`, `backup` and `import` deliver neither.
In remote mode only `agentfeedback ingest` delivers it, on demand and with the counts (`--json` for one JSON object); `ingest` works in local mode too.
Nothing watches the directory.

- Each row gets `context.origin` `inbox` (a `context` that is not an object is kept in the payload as `context_raw`).
  A file without a `key` gets one derived from its name and bytes, so the same file delivered twice is one row.
- Filed (created or already stored): moved to `inbox/done/<id>-<name>`.
  Refused (not one JSON object, over the 10 MiB create limit, refused by the server, or a key that names another report): moved to `inbox/rejected/<name>` (the time added when that name is taken), with `<name>.reason` holding the outcome line and the server's error body.
  Not delivered now (database busy, server unreachable, wrong key or URL): left in place, and the pass stops there.
  A file that is not one JSON object and was written in the last minute is left too, since a writer may still be writing it.
- Candidates are sorted by name.
  Each completed or deadline-shortened pass atomically saves its last visited name in `inbox/.cursor`; the next pass starts after it and wraps, even if that file was removed.
  The first retry still stops a pass, but advances this cursor: repeated invocations over a stable finite inbox eventually reach healthy files behind a retrying one.
  A wrong-key/URL Hold stops without advancing past that candidate.
  Files are never rejected merely for retrying.
  This is not same-pass fairness or a guarantee under indefinitely changing input.
- `inbox/.cursor.lock` serializes passes, including cursor publication; waiting for it honors the pass's cancellation or deadline.
  Healthy scheduler metadata alone does not make an empty inbox perform database writes.
  A crash before publication can replay a file through the existing keyed deduplication; no pending file is deleted by scheduling.
  On Windows the cursor file is synced before rename, but directory syncing is unavailable, so power loss can replay an older cursor.
  Invalid or unwritable scheduler state fails explicit `ingest` or is logged by the start-up pass; fix the state or permissions before retrying.
  To reset a corrupt cursor, stop concurrent client commands, remove only `inbox/.cursor`, and retry; pending files remain and keyed deduplication protects replay.
  Abandoned `.cursor-<uuid>` temporary files can also be removed while commands are stopped.
  Never remove `.cursor.lock` while a command might hold it.
- Only regular files directly in `inbox/` whose names end in `.json` and do not start with `.` are read, so a writer writes `.<name>.tmp` and renames it.
  Never mutate a published file in place, including a same-inode, same-size rewrite with its timestamp preserved; such writes are unsupported.
  A symlink or any other entry is never read: `ingest` names it on stderr, the client log records it, and it stays until removed.
  A file over the create limit is refused from its size, unread.
  Every file operation stays inside the inbox directory, and a file replaced under the same name while it was being delivered is left for the next pass, not moved.
- The writer creates `inbox/` `0700`; the client creates `done/` and `rejected/` `0700` and writes `.reason` and scheduler files `0600`.
  `doctor` reports looser modes on these directories, not their individual files.
  The inbox, like the database, belongs to the one OS user who owns the data directory.

### Web UI

```bash
agentfeedback ui                                 # prints http://127.0.0.1:<port>/<token>/; Ctrl-C stops it
agentfeedback ui --addr 127.0.0.1:8095           # a fixed port
agentfeedback ui --server https://feedback.example.com   # remote queue and stats with the configured key; sessions stay local
```

`ui` serves read-only queue, record, stats and session-status pages until Ctrl-C.
The queue, records and stats come from the local database or, with `--server` or a configured `url`, from that server; sessions always come from this machine's harness stores and data-directory database.
In local mode it opens the database as `submit` and the read commands do, which migrates it and delivers the due spool and inbox entries at start; the pages themselves write nothing.
The pages:

- **Queue:** 50 rows a page, newest first, with filters for project, category, harness, model, origin (`context.origin`, matched exactly as typed), kind, state (open, processed, all) and since (1 h, 24 h, 7 d, 30 d, all).
  `install-check` rows are left out unless a kind is given, as `list` does.
- **Record:** every field, the context and the payload, and the warnings the stored record still carries, recomputed by decoding it again (the warnings returned when it was created are not stored).
- **Stats:** totals, groups by kind, project, harness, category and origin, and the recurring content hashes, under the same filters.
- **Sessions:** every implemented harness reader's store state, location, problems and session counts by state, plus the saved selection.
  This page reads local harness stores and the data-directory database in both modes, without contacting a server.
  Normal database initialization and migrations may run; viewing status does not change session state or selection, and shows no digest content.

`--addr` takes a loopback IP or `localhost` with a port (`0`, the default, picks one) and refuses anything else.
The token in the URL is new at every launch: open the printed URL, not a bookmark.
Writes (`done`, `undo`) are not available from the page.
The threat model is in [security.md](security.md#access-and-network).

## Canonical issues

<a id="read-filters-and-explicit-paging"></a><a id="reasoned-mutations"></a>
The `agentfeedback issues` commands, their filters, paging and mutation bodies are described in [issues.md](issues.md).

## Bare binary (no Docker)

With an installed `agentfeedback` binary, on the machine that runs the server:

```bash
agentfeedback serve --init                       # [--dir D] [--db PATH] [--port N] [--force]
agentfeedback server install --systemd           # Linux user unit; or --launchd (macOS), or --compose [--image REF]
```

`serve --init` writes two files, both `0600`, into `${XDG_CONFIG_HOME:-~/.config}/agentfeedback/server` (`--dir`): `api-key`, a new random key, and `serve.env`, the three variables `serve` reads (`API_KEY_FILE`, `DATABASE_PATH`, default `${XDG_DATA_HOME:-~/.local/share}/agentfeedback/agentfeedback.db`, and `HTTP_LISTEN_ADDR=127.0.0.1:<port>`, port 8090 by default).
Its last stdout line is a JSON outcome, the only place the key is printed.
An existing file is refused; `--force` replaces both and rotates the key.
Paths may hold only letters, digits and `/ . _ - + @ , =`; `serve --init` and `server install` are not supported on Windows.
Run it in the foreground with `set -a; . <dir>/serve.env; set +a; agentfeedback serve`.

`server install` reads `serve.env` and writes exactly one file; it starts, enables and reloads nothing and prints the commands to do so (the JSON outcome's `next`).
An existing file is refused without `--force`.
`serve.env` may also set `PUBLIC_URL` and `MCP_INSTRUCTIONS` (see [Configuration](#configuration)); `serve --init` writes neither.
Write `MCP_INSTRUCTIONS` as one line in single quotes with no single quote or backslash inside, such as `MCP_INSTRUCTIONS='File one report per task.'`: the shell and systemd both read `serve.env`, and only that form means the same to both.
`PUBLIC_URL` must already be in normalised form (one trailing slash is allowed), since the shell reads it too.
`server install` refuses any other key, an unusable or non-normalised `PUBLIC_URL` and any other form of `MCP_INSTRUCTIONS`; the systemd unit reads both through `serve.env`, and the plist and `compose.yaml` copy them when set.

| Mode | Writes | Next commands |
|---|---|---|
| `--systemd` (refused as root) | `${XDG_CONFIG_HOME:-~/.config}/systemd/user/agentfeedback.service` | `systemctl --user daemon-reload`, `systemctl --user enable --now agentfeedback.service`, `systemctl --user status agentfeedback.service`; `loginctl enable-linger "$USER"` keeps it running without a login session |
| `--launchd` | `~/Library/LaunchAgents/dev.agentfeedback.serve.plist`, logs in `~/Library/Logs/agentfeedback/serve.log` | `launchctl bootstrap gui/$(id -u) <plist>`, `launchctl kickstart -k gui/$(id -u)/dev.agentfeedback.serve`, `launchctl print gui/$(id -u)/dev.agentfeedback.serve`; the plist copies `serve.env`, so after editing it rerun with `--force`, then `launchctl bootout` and `bootstrap` |
| `--compose` | `<dir>/compose.yaml`: the image (`--image`, default the release's own tag), run as your uid:gid, the key as a file secret, the database directory as `/data`, published on `127.0.0.1:<port>` | `docker compose -f <dir>/compose.yaml up -d`, `... ps`, `... logs -f agentfeedback` |

Backup for systemd and launchd: `set -a; . <dir>/serve.env; set +a; agentfeedback backup <db dir>/agentfeedback-$(date -u +%Y%m%dT%H%M%SZ).db`; for compose, the [physical backup](#backups) with `-f <dir>/compose.yaml`.
Exposing the server beyond `127.0.0.1` is your decision ([security.md](security.md)).
The compose form runs the container as your uid:gid, which rootless Docker or userns-remap may not map to the owner of the key file and database directory; there, use the root-based stack of [Run locally](#run-locally).
Rotate the key with `agentfeedback serve --init --force`, then the restart command for your form (`server install` lists it in `next`).

Wire a client on the same machine and verify the whole path:

```bash
agentfeedback doctor --init --url http://127.0.0.1:8090 --key-from-stdin < ~/.config/agentfeedback/server/api-key
agentfeedback doctor --e2e          # submit, list and mark one install-check row; --json for one line per step
```

`doctor --e2e` sends straight to the server (no spool, no client log line), stops at the first failing step and exits 1.
Its row has kind `install-check`, which `list`, `stats`, `digest` and `migrate` leave out unless `--kind` or `--include-kind` names it, and is marked processed with verdict `install-check`.

## Wire the harnesses

Wiring is described in [harnesses.md](harnesses.md): `init`, `install`, `uninstall`, the harness table, the hook and the install manifest.

## Build from source

The release binaries are built with exactly this line, so building a release tag yourself gives the same file, byte for byte, as the binary in that release's archive: what you compiled is what releases ship.
Needs Git and Go 1.21 or later; `GOTOOLCHAIN` fetches the toolchain the release pins.

```bash
git clone https://github.com/AgentFeedback/agentfeedback.git && cd agentfeedback
git checkout vX.Y.Z
GOTOOLCHAIN=$(awk '$1 == "toolchain" { print $2 }' go.mod) CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w -X main.version=X.Y.Z -X main.commit=$(git rev-parse HEAD)" \
  -o agentfeedback ./cmd/agentfeedback
./agentfeedback version
```

`X.Y.Z` is the tag without the `v`; `GOOS` is `linux`, `darwin` or `windows` (name the output `agentfeedback.exe`), `GOARCH` is `amd64` or `arm64`.
The toolchain is the `toolchain` line of `go.mod`, downloaded from the Go module proxy and verified against the Go checksum database.
The binary embeds the Git revision and whether the tree was modified, so the result is identical only from a Git checkout of the tag with no changed or untracked files (the output names above are ignored by Git); a source archive without `.git` builds a working but different binary.
To compare with the release: `sha256sum agentfeedback` against `tar -xOzf agentfeedback_X.Y.Z_linux_amd64.tar.gz agentfeedback | sha256sum` (`shasum -a 256` on macOS).
[releases.md](releases.md#reproducing-a-release) covers the archives.

Without a checkout, `go install` builds the same tag from the module proxy:

```bash
go install github.com/agentfeedback/agentfeedback/v4/cmd/agentfeedback@vX.Y.Z
```

The tag's major version must match the `/v4` in the module path: the Go tool refuses a `v3` tag for this path.
The binary lands in `$(go env GOBIN)` (`$(go env GOPATH)/bin` when unset).
It is not byte-identical to the release: it is built without the ldflags, `-trimpath` and `CGO_ENABLED=0` above and from the module proxy's source archive, which carries no Git metadata, so the version comes from the toolchain's build information and `agentfeedback version` prints `agentfeedback vX.Y.Z (commit unknown, go1.N.M)`: the tag with its `v`, no commit, and the Go version that built it.
`doctor`'s minimum-version check reads both spellings.
Git-describe builds (`v4.0.0-3-gabc1234`), versions ending in `-dirty`, and Go pseudo-versions compare as `unknown`, not as releases below the server's minimum.
Use a tagged release when a definite compatibility check is needed.

### Nix

With Nix flakes enabled, build or run the source package:

```bash
nix run github:AgentFeedback/agentfeedback -- version
nix build github:AgentFeedback/agentfeedback
```

The flake provides native x86-64 and ARM64 packages for Linux and macOS.
Pin a release by appending `/vX.Y.Z` to the repository reference (choose a release containing `flake.nix`).
In a checkout, use `nix build` and `nix run . -- version`.
The pinned nixpkgs toolchain and dependency hash make this a source build, not a download of the release binary; it is not byte-identical to the release archive.

## Deploy to a host

Prerequisites on the host: Docker with Compose, `curl` 7.71 or newer, `openssl`, SSH access.
The image `ghcr.io/agentfeedback/agentfeedback` is published by each release ([releases.md](releases.md)) for `linux/amd64` and `linux/arm64`, under three tags:

| Tag | Example | Pin it |
|---|---|---|
| the version, without the `v` | `4.0.0`, `4.0.0-rc.1` | yes |
| the full commit SHA of the release | `df87a9c…` (40 hex digits); a stable release cut from the same commit as its last rc moves it to the stable build | yes |
| `latest` | stable releases only; pre-releases never move it | never |

The image is distroless: the binary `/opt/agentfeedback` (the entrypoint; `CMD ["serve"]`, so a container started with no arguments serves), CA roots and timezone data, and no shell, package manager or `curl`, so it carries no healthcheck; check readiness from the host with `GET /ready`.
It runs as uid 10001 with the database at `/data/agentfeedback.db` on the `/data` volume.
The package must be publicly pullable (GitHub package settings) or the host must be logged in to GHCR.

```bash
DEPLOY_REMOTE=user@host bash scripts/deploy.sh <commit-sha>
```

`scripts/deploy.sh`:

1. copies `infra/agentfeedback/docker-compose.deploy.yml` to `~/agentfeedback/docker-compose.yml` on the host;
2. creates `~/agentfeedback/.env` with a generated `API_KEY` on first deploy and preserves it afterwards;
3. writes `AGENTFEEDBACK_IMAGE=ghcr.io/agentfeedback/agentfeedback:<commit-sha>` into that `.env` so the pinned image survives later `docker compose up` calls;
4. runs `docker compose pull && docker compose up -d --wait` and checks `/ready`.

Always deploy a version or a commit SHA, never `latest`, so the host pins what it runs.
`DEPLOY_REMOTE`, `DEPLOY_IMAGE` and `DEPLOY_DIR` (remote directory, default `~/agentfeedback`, which the sections below assume) can live in the gitignored `.private/deploy.env`.

The stack binds `127.0.0.1:8090` on the host.
To serve other machines, set `AGENTFEEDBACK_BIND_ADDRESS=0.0.0.0` in the host `.env` only inside a trusted network or behind TLS; see [security.md](security.md).

## Configuration

Environment variables read by the binary:

| Variable | Default | Meaning |
|---|---|---|
| `API_KEY` | required | the shared key every client sends |
| `API_KEY_FILE` | unset | `serve` reads the key from this file instead (trimmed; exactly one key); setting both is an error |
| `DATABASE_PATH` | `${XDG_DATA_HOME:-~/.local/share}/agentfeedback/agentfeedback.db` (created on first start); the image sets `/data/agentfeedback.db` | SQLite file; its directory must be writable, and an explicitly set one must already exist |
| `HTTP_LISTEN_ADDR` | `127.0.0.1:8090`; the image sets `0.0.0.0:8080`, which Compose maps to `127.0.0.1:8090` | listen address of `serve` |
| `GRACEFUL_SHUTDOWN_TIMEOUT` | `30s` | drain time for in-flight requests |
| `SERVICE_VERSION` | build default | reported in logs |
| `LOG_LEVEL` | `info` | `debug` or `info` |
| `PUBLIC_URL` | unset | base URL that `/skill` and the MCP server instructions name, such as `https://feedback.example.com`; unset derives it per request from `Host` and `X-Forwarded-Proto`; an unusable value (not http or https, credentials, a query) stops `serve` at start |
| `MCP_INSTRUCTIONS` | unset | text appended to the MCP server instructions after a blank line |
| `INGEST_SCRUB` | `off` | `on` replaces known secret formats in every string value of a submission body (never member names) with `[REDACTED:<class>]` before decoding, storing and hashing it, and logs the counts per class (never the text); the response carries no warning. Turning it on changes the `content_hash` of a body that contains a matched secret, so a keyed replay of a row stored with scrubbing off answers `replay_mismatch`. Any value other than `on` or `off` stops `serve`, `import` and `backup` at start (they read the same environment); `import` never scrubs ([security.md](security.md#what-gets-stored)) |

Compose-level variables (`infra/agentfeedback/.env`): `API_KEY`, `AGENTFEEDBACK_IMAGE` (deploy stack only), `AGENTFEEDBACK_BIND_ADDRESS`, `PUBLIC_URL`, `MCP_INSTRUCTIONS`, `INGEST_SCRUB`.

### Machine settings

`agentfeedback config` opens a numbered menu on a terminal.
Without a terminal it exits 2 with guidance to use `config show`, `get` or `set`; it never waits for input.
`config show --json` reports each known value with its source (`flag`, `environment`, `file` or `default`), whether it is set and whether it is editable.
The API key is always masked.
`show` and `get` accept `--local` or `--server URL` as read-only destination overrides.

```bash
agentfeedback config show --json
agentfeedback config get sessions.quiet
agentfeedback config set sessions.quiet 10m
agentfeedback config set collect.deny_paths '~/private,~/clients'
```

`get` prints one scalar or a JSON list.
An unset optional value produces no output and exits 3.
Unknown keys and attempts to set read-only keys exit 2 with guidance; values rejected by `set` are not echoed.

The editable keys are:

- `collect.deny_paths`, `collect.opt_in_paths`: comma-separated paths or a JSON string array; an empty value clears the list.
  Paths must be absolute or start with `~/`.
- `collect.opt_in_only`, `collect.disabled`, `context.cwd`, `detect.nudge`: `true` or `false`.
- `sessions.quiet`: a positive Go duration, such as `5m`.
- `detect.same_tool`, `detect.same_command`, `detect.session_failures`, `detect.interval_minutes`, `detect.max_per_session`: positive integers.
  The interval must fit in a Go duration (at most 153722867 minutes).

Each edit atomically replaces this machine's `config.toml` with mode 0600.
CLI writers serialize updates using the persistent `config.toml.lock` file beside it.
Symlinked config files and competing case variants of known keys are refused rather than replaced or reordered.
Unknown keys and destination credentials survive; TOML comments and formatting do not.
The destination, key and other known settings are read-only here: use `init` or `doctor --init` for the destination and key.
They can extend a settings-only file; `doctor --init --force` replaces configured credentials while preserving machine settings.
Menu options list harnesses and install or uninstall one named harness through the existing installer, with its normal prompts and ownership rules.

The view separately shows the current directory's repository narrowing and the organisation's session policy, both read-only.
Displaying policy may contact the configured server, subject to its cache and backoff; it never uploads transcripts.
Outside Git, only the directory's session-push restriction applies.
Repository restrictions are not writable machine settings and cannot grant capture permission.

### Session policy settings

The client's `config.toml` accepts:

```toml
[sessions]
quiet = "5m"
policy_ttl = "5m"
push_batch = 5
push_budget = "90s"
```

These are the defaults: the quiet period, policy cache lifetime, batch limit and upload time budget.
Durations use Go duration syntax; nonpositive values keep defaults and malformed durations are configuration errors.
`doctor` reports unknown keys.
A repository's `.agentfeedback.toml` accepts only `[sessions] push = false`: a veto, never permission to collect.
An unreadable, malformed or symlinked repository file, or an invalid `sessions.push` value, blocks uploads rather than bypassing a possible veto.

`init`, `doctor` and `sessions status` discover the configured server's session policy and include `capture` in JSON output.
`init` prints the status line on stderr; the other two print it on stdout.
The org decides whether processing is enabled; no new consent question is asked.
The line names the org, server, quiet period and retention, or explains why only friction reports apply.
Missing retention metadata means "per the org's retention setting".
Policy discovery itself does not upload transcripts; an eligible CLI invocation can also trigger the [automatic sweep](sessions.md#automatic-sweep).

The data-directory database caches policy per server and org in `capture_policy`, including the consent start and last printed notice version.
Cached permission is bound to the configured credential; changing the key requires fresh policy discovery.
Concurrent refreshes cannot replace a newer policy response with an older one.
Disabled-to-enabled starts a new consent period.
Only successful enabled text output records the notice as printed; JSON output does not.
Unsupported servers are retried no more than daily, even across these commands; a 429 waits for `Retry-After` (60 seconds when absent).
`doctor` reports unauthorized and suspended policy reads with a next step.
Local mode makes no policy request.

Use [`agentfeedback sessions push`](sessions.md#push) for manual transcript uploads.
`--due` applies the configured quiet interval, batch and budget; named references bypass only the quiet interval.
`sessions list` and `sessions status` show upload progress independently of digest/mark progress.
`doctor` and `sessions status` also expose the last automatic push record.
Native omp and pi capture, including pi's local reader, is described in [Session stores](session-stores.md); support is fixture-tested, not a claim of live harness verification.
Their ordered capture revisions persist in the data-directory database independently of digest progress.
The nonblocking automatic sweep coalesces triggers and delays rechecks until quiet sessions and deferred batches have been handled; parents do not wait.
Each pass retains the configured batch and upload budget and rechecks the existing consent and repository restrictions.
It installs no new hook, resident daemon or scheduler.
The OSS server has no upload routes; its unsupported policy prevents the automatic sweep.
See [Automatic sweep](sessions.md#automatic-sweep) for triggers and bounds.

### MCP and discovery

- `POST /mcp`: remote MCP server over Streamable HTTP, stateless (no `Mcp-Session-Id`; `GET` and `DELETE` answer 405).
  It takes the API key header like `/api/v1/*` (`Authorization: Bearer <key>` or `X-Api-Key: <key>`) and checks it before anything else.
  Six tools: `submit_feedback`, `list_submissions`, `get_submission`, `stats`, `mark_processed`, `get_schema`, each answering with the REST body of its route.
  `agentfeedback mcp` serves the same tools over stdio: on the local database with no key in local mode; with a server URL configured, it relays them to `<server>/mcp` with the configured key (it connects at start and exits 1 on stderr when the server, the key or the endpoint does not answer).
  Either way it adds the session tools and `submit_feedback`'s `context_from` argument, answered on this machine ([sessions.md](sessions.md#mcp-tools)), and the server instructions say so.
  `--local` forces the local database, `--server URL` that server (the entry install writes for a server passes it).
  A forwarded call has 60 seconds; a call whose upstream session is gone reconnects and is retried once; a remote tool without an object input schema is not served (one warning on stderr).
- `POST /mcp/{project}`: the same, with `project` preset for the connection; `submit_feedback`, `list_submissions` and `stats` then take no `project` argument.
  `get_submission` and `mark_processed` take ids and are not scoped by the preset; `get_schema` neither.
- An MCP request body may be up to 10551296 bytes (the 10 MiB create limit plus 64 KiB for the JSON-RPC message); a larger one is 413 `request_too_large`.
  The tools apply the create and mark limits to their arguments.
- `GET /skill?format=skill-md|agents-md|prompt` and `GET /.well-known/agentfeedback.json` need no key and carry nothing that was submitted; discovery names the service version, and the `prompt` format the server's base URL.
- Behind a reverse proxy, set `PUBLIC_URL`, or forward the public `Host` and `X-Forwarded-Proto`, so `/skill` and the MCP instructions name the address clients use.

## Backups

Two complementary forms.

**Physical backup** (fastest restore, a complete database file):

```bash
cd ~/agentfeedback
docker compose exec agentfeedback /opt/agentfeedback backup /tmp/backup-$(date -u +%Y%m%dT%H%M%SZ).db
mkdir -p backups
docker compose cp agentfeedback:/tmp/backup-<stamp>.db ./backups/
```

The copy goes to the container's `/tmp`, not the database volume, and is gone when the container is recreated (the image has no `rm` to delete it sooner).

`agentfeedback backup <dest.db>` uses SQLite's `VACUUM INTO`, which is safe on a live database in WAL mode, so the service keeps running.
It refuses an existing destination and a `DATABASE_PATH` that does not exist.
Never copy `agentfeedback.db` from the volume while the service runs; the `-wal` file holds committed data the main file lacks.

**Logical backup** (portable, inspectable, the migration format):

```bash
curl -sS --fail -H "Authorization: Bearer $AGENT_FEEDBACK_API_KEY" \
  "$AGENT_FEEDBACK_URL/api/v1/export" > feedback-$(date -u +%Y%m%d).ndjson
tail -n 1 feedback-*.ndjson   # the trailer: {"export_complete":true,"count":…,"sha256":…}
```

The export is format 2: a header line, one line per record (tombstones included), and a trailer with the record count and the SHA-256 over the record lines.
A file without the trailer is incomplete.
Store backups off-host and restrict them: they contain everything agents reported.

The export carries records only; the session watermarks of `agentfeedback sessions` (`sessions_seen`, `triage_state`) are not in it, and a database restored from an export offers every session as `new` again.
`agentfeedback backup` copies the whole database, those tables included.

## Restore and migration

**Restore a physical backup**: stop the service, replace `/data/agentfeedback.db` in the volume and remove the `-wal`/`-shm` files beside it, from a throwaway container (the image has no shell), then start it and check `/ready`:

```bash
docker compose stop agentfeedback
docker run --rm --volumes-from "$(docker compose ps -aq agentfeedback)" -v "$PWD/backups:/backups:ro" alpine:3.24.1 \
  sh -c 'rm -f /data/agentfeedback.db-wal /data/agentfeedback.db-shm && cp /backups/backup-<stamp>.db /data/agentfeedback.db && chown 10001:10001 /data/agentfeedback.db'
docker compose start agentfeedback
```

**Restore a logical export** (format 2) into the service's database:

```bash
docker compose stop agentfeedback
docker compose run --rm -v "$PWD/feedback.ndjson:/import.ndjson:ro" agentfeedback import --dry-run /import.ndjson
docker compose run --rm -v "$PWD/feedback.ndjson:/import.ndjson:ro" agentfeedback import /import.ndjson
docker compose start agentfeedback
```

`agentfeedback import [--dry-run] <file>` verifies the whole file (header, record count, digest, every record, each `content_hash` recomputed) before it writes anything, then restores it in one transaction.
Records keep their `id`, `uid`, `content_hash`, payload bytes, timestamps and processing fields, and tombstones stay tombstones; the id sequence moves past the highest id in the file, so a restored id is never handed out again.
A record whose `uid` is already stored is skipped whatever the two contain (a mark or redaction in the file does not reach the stored row), so running the same restore twice changes nothing.
Restore rejects source ID `9223372036854775807` before any writes, including dry runs and records that would otherwise be skipped.
Other positive int64 IDs remain accepted, but headroom is finite: restoring `9223372036854775806` allows one subsequent distinct create at `9223372036854775807`; the next distinct create cannot allocate another ID.
This safeguard does not repair an already exhausted database.
HTTP import assigns fresh local IDs and does not apply this restore-only restriction.
A record whose `id`, or whose `(kind, key)` with different content, belongs to another stored record is skipped and listed under `conflicts` (`id_taken`, `key_mismatch`); conflicts never fail the restore.
It prints one JSON line (`imported`, `skipped`, `conflicts`, `warnings`, `first_id`, `last_id`, `dry_run`); `--dry-run` reports the same counts and writes nothing; a rejected file writes nothing either, and a dry run against a `DATABASE_PATH` that does not exist reports a restore into an empty database without creating it.
Stop the service first, as above: a restore, dry run included, holds the database's only writer until it finishes.
The file is read whole into memory, so the host needs a few times its size free.
Flags go before the file name.

**Move to another server** with `agentfeedback migrate`, run from any machine whose client is configured with the source's URL and key:

```bash
printf '%s' "$TARGET_KEY" | agentfeedback migrate --to https://target --to-key-from-stdin \
  [--kind K] [--include-kind K] [--since T] [--limit N] [--dry-run]
```

It pages the source's export and writes each chunk to the target's `POST /api/v1/import` ([openapi.yaml](openapi.yaml)), which keeps uid, content_hash, the timestamps and the processing fields and assigns new ids.
The target skips uids it already holds, so a re-run only adds what is missing, and marks or redactions made on the source after a record moved do not propagate.
`install-check` rows stay behind unless `--kind` or `--include-kind` names that kind.
A record whose (kind, key) the target holds under another uid is printed as one `conflict` line and skipped.
The run stops at the first failure and says how many records landed.
`--dry-run` sends no record (it still reads the target's metadata and tombstones): it prints the count per kind, the first record of each, and the source tombstones the target still holds unredacted; redact those on the target by hand.
`--to cloud` targets the hosted service at `https://api.agentfeedback.dev` (a private preview).
`--local` reads the data-directory database instead of the configured server: a switch from local mode to a server never forwards the local reports by itself, so `init --server` and `doctor --init` name them under `local_reports` with this command (`init` offers to run it on a terminal).

## Upgrading and downgrading

The newest binary wins.
Every binary migrates the database forward when it opens it (`serve` at startup, a local-mode command on its first request), and a binary older than the database's schema refuses it rather than writing rows the schema no longer expects: the command exits 1 with `database schema is newer than this binary supports`, and `client.jsonl` gets an `error` line whose reason starts with `schema_too_new`;
`submit` spools its report instead ([Local mode](#local-mode-no-server)).
Harness hooks never open the local database, so a stale hook binary shows up in `agentfeedback doctor`, which lists the binary each harness's hook runs, its version, and the `agentfeedback` on `PATH`, and reports a hook binary that is missing, does not answer `version --json`, or is older than the one running `doctor` when both versions are comparable releases.
Git-describe, dirty and Go pseudo-version builds also skip this hook-version comparison.
Keep one binary per machine, and after an upgrade rerun `agentfeedback install <harness>` from it when `doctor` names an older one.

Upgrade: replace the binary (or `bash scripts/deploy.sh <new-commit-sha>` for the image) after a backup.
Schema changes are forward only; rolling back the binary or the image does not roll back the schema.

Downgrade: with the newest binary, `agentfeedback backup <copy.db>` and `agentfeedback export > records.ndjson` (or keep an export you already have); then move `agentfeedback.db` and its `-wal` and `-shm` files aside (a server with its own `DATABASE_PATH` points that at a new file instead) and run the older binary's `agentfeedback import records.ndjson`, which creates the database.
Import keeps the ids.
The backup stays as the copy to return to.

From v3 to v4 the database starts over: a v4 binary refuses a v3 database at startup and names the path.
Keep the old database with the image that wrote it, point `DATABASE_PATH` at a new file (a new volume), and start empty.
A v3 export is not format 2, so `agentfeedback import` does not take it.

## Key rotation

No overlap window.
For the compose stacks, edit `API_KEY` in the host `.env` and run `docker compose up -d`; for a server from `serve --init`, run `agentfeedback serve --init --force` and the restart command of your form ([Bare binary](#bare-binary-no-docker)).
Then update the key on every client (`agentfeedback doctor --init --url <URL> --key-from-stdin`, or `AGENT_FEEDBACK_API_KEY`).
Spooled payloads on clients retry with the new key on their next call.
Local mode has no key.

## Retention

Nothing is deleted automatically.
`processed` means acted on, not removed.
To purge, export first, then delete with an explicit predicate from a throwaway container that mounts the service's volume (the image has no shell and no `sqlite3`), for example rows processed more than a year ago.
It is safe while the service runs (WAL mode, a 5 s busy timeout); the final `chown` keeps any file it created writable by the service's uid:

```bash
docker run --rm --volumes-from "$(docker compose ps -q agentfeedback)" alpine:3.24.1 sh -c 'apk add --no-cache sqlite >/dev/null && sqlite3 -cmd ".timeout 5000" /data/agentfeedback.db "DELETE FROM submissions WHERE processed_at < (unixepoch() - 31536000) * 1000000"; s=$?; chown 10001:10001 /data/agentfeedback.db*; exit $s'
```

Client spools live in `~/.local/share/agentfeedback/spool/` on each producer and age out (frictions bound to a server after 20 hours; everything else, local-bound frictions included, after 30 days): the next flush bound to an entry's destination deletes it, which a local-mode command's start-up pass does for local ones, and logs an `error` line in `client.jsonl`;
an entry bound to a server this machine no longer uses stays until a flush to that server runs.

## Monitoring

- `GET /health`: process is up.
  `GET /ready`: database answers and schema is current; `503` while shutting down.
- `GET /metrics` (Prometheus): `http_requests_total` and `http_request_duration_seconds` by route, method and code; `submissions_created_total` by outcome; `agentfeedback_submissions_unprocessed` (the backlog); `agentfeedback_db_bytes` (database plus WAL size); `agentfeedback_sqlite_busy_total` (writes that waited out the busy timeout, should stay at zero).
- Logs are JSON on stdout: `docker compose logs -f agentfeedback`.

## Uninstall

Two independent parts: the skills on each machine and the service (the compose stack below, or a service from `server install`).
Take a backup before removing any service; the data is gone with the volume.

### Skills, on every machine that has them

1. Run `agentfeedback uninstall all` first: it removes what `agentfeedback install` wired, the `agentfeedback-triage` skill it wrote included, and restores the files it changed.
2. Find the installed copies (`agentfeedback`, `agentfeedback-docs`, `agentfeedback-triage`) in every harness skills directory you use, e.g. `ls -la ~/.claude/skills | grep feedback`.
   Entries may be symlinks into a shared checkout; remove the links, then the checkout if nothing else uses it.
3. Flush or discard unsent payloads first: `agentfeedback flush` sends whatever is spooled; or delete `~/.local/share/agentfeedback/spool/` and `~/.local/share/agentfeedback/rejected/` to drop it.
4. Remove the directories or links, then `rm -rf ~/.cache/agentfeedback` (the client log and digests), and the binary: `rm "$(command -v agentfeedback)"` (`scripts/install.sh` puts it in `~/.local/bin`).
   `~/.local/share/agentfeedback/` also holds the local-mode database; back it up with `agentfeedback backup` first if the reports matter, then remove it.
5. Remove `AGENT_FEEDBACK_URL`, `AGENT_FEEDBACK_API_KEY`, `AGENT_FEEDBACK_MACHINE`, `AGENT_FEEDBACK_MODEL`, `AGENT_FEEDBACK_HARNESS`, `AGENT_FEEDBACK_SESSION_ID` `AGENT_FEEDBACK_REVIEW_DIRS` and `AGENT_FEEDBACK_TRIAGE_ROOTS` (plus `TYPESAFE_API_KEY` if only triage used it) from shell profiles (`grep -n AGENT_FEEDBACK ~/.zshenv ~/.zshrc ~/.bashrc ~/.profile 2>/dev/null`).
6. Remove any directive in your agent system prompt that tells agents to submit friction, and any hook in a review runner that submits reviews.

### The service

On the host, in the directory holding `docker-compose.yml` (default `~/agentfeedback`):

```bash
cd ~/agentfeedback
docker compose exec agentfeedback /opt/agentfeedback backup /data/final.db && docker compose cp agentfeedback:/data/final.db ./final-backup.db   # keep a copy elsewhere
docker compose down -v          # stops the container and deletes the agentfeedback-data volume
docker image rm $(sed -n 's/^AGENTFEEDBACK_IMAGE=//p' .env)
cd ~ && rm -rf ~/agentfeedback  # compose file, .env with the API key, local backups
```

Skip `-v` and the last line to keep the data for a later reinstall.
Also remove any reverse-proxy or firewall rule that exposed port 8090, and any monitoring scrape of `/metrics`.

### A service from `server install`

Back up first with the backup command `server install` printed (its `next`) and move the backup out of the database directory (it is written beside the database, `/data` for compose, which the last command below removes).
Then stop the service and remove its file, for the form you installed:

```bash
systemctl --user disable --now agentfeedback.service && rm ~/.config/systemd/user/agentfeedback.service && systemctl --user daemon-reload
launchctl bootout gui/$(id -u)/dev.agentfeedback.serve && rm ~/Library/LaunchAgents/dev.agentfeedback.serve.plist && rm -rf ~/Library/Logs/agentfeedback
docker compose -f ~/.config/agentfeedback/server/compose.yaml down --rmi all
```

Then remove the server directory (`api-key`, `serve.env`, `compose.yaml`) and the database with its `-wal` and `-shm` files, or keep them for a later reinstall: `rm -rf ~/.config/agentfeedback/server ~/.local/share/agentfeedback`.
Paths are the defaults; `--dir`, `--db` and the `XDG_*` variables move them.
If you ran `loginctl enable-linger "$USER"` only for this server, undo it with `loginctl disable-linger "$USER"`.

### Verify

`curl -s -o /dev/null -w '%{http_code}\n' http://<host>:8090/health` must fail to connect; `docker ps -a | grep agentfeedback` and `docker volume ls | grep feedback` must be empty; a fresh shell must have no `AGENT_FEEDBACK_*` variables.
