# Develop AgentFeedback

How to change the service and the skills, verify, and release.
Read [api.md](api.md) first if the change touches the HTTP surface.

| Section | Read when |
|---|---|
| [Layout](#layout) | You look for the package, script or directory that holds something, or the tools the gates need |
| [Commands](#commands) | You need the `just` recipe or script for a task, or the Nix package check |
| [Rules that are not visible in the code](#rules-that-are-not-visible-in-the-code) | You are about to change anything: the rules that span packages, and what must move in the same commit |
| [Verification before you are done](#verification-before-you-are-done) | You run a gate, read its result, or add a check |
| [Release](#release) | A pointer to [releases.md](releases.md), for cutting a release |

## Layout

- `cmd/agentfeedback/`
  main: bare invocation prints help;
  server `serve` (internal/api; key from API\_KEY or API\_KEY\_FILE), `serve --init` (api-key and serve.env), `server install --systemd|--launchd|--compose` (writes one service file, starts nothing), `import [--dry-run] <export.ndjson>` (restore keeping ids), `backup <dest.db>`;
  client `doctor`, `doctor --init`, `doctor --e2e` (submit, list, mark one install-check row, no spool), `submit` (friction|review|\<kind>, --stdin, --dry-run), `flush`, `hook <harness> <event>` (what the harness hooks run:
  per-session failure counts over internal/detect, the note in the harness's output form, the end-of-turn flush in remote mode), `ingest` (the file inbox, also delivered by the start-up pass of every local-mode command), `mcp` (the MCP tools over stdio: on the local database, or in remote mode relayed to the configured server's /mcp through internal/mcp NewRelay;
  the session tools and submit\_feedback's context\_from, which shares submit --context-from's body building, answered on this machine in both modes), `sessions` (list, digest, mark, status and skills over internal/sessions, always on the data-directory database, and transcript, which opens no database;
  `submit --context-from` files from a digest event), `report` (check and render a checkup report over internal/report, no database, nothing sent), `ui` (read-only loopback web page over internal/ui), `version`, `schema`, `skill` (render, render docs, reminder), `prime` (the guidance the session-start hooks print), `init` (local unless a server is named, config.toml only then;
  wires through install's code, runs the doctor --e2e check, prints the next steps), `install` and `uninstall` (wire the skill, the hooks, the rule section or the MCP entry into the coding-agent harnesses through internal/harness;
  `install --check` reads the rule sections, `install --project` writes the pointer section into a repository's instruction file), `flush --hook` (what older installs wired), read and processing `list`, `get`, `stats`, `done`, `undo`, `redact`, `rekind`, `export` (streamed, trailer verified), `digest`, `migrate` (to cloud or a URL through its import route, target key from stdin),
  settings resolved flag > AGENT\_FEEDBACK\_\* env > config.toml (API key:
  env > config only);
  no url configured means local mode: the same commands over the API handler in-process on the data-directory database (internal/localmode), `--local` and `--server URL` override per invocation;
  coverage.toml maps every OpenAPI operation, parameter and body property to a command, flag or argument, or lists it with a reason, and its \[local\] table lists every flag and argument of each `sessions` and `report` subcommand, `init`, `install` and `prime` (checked by coverage\_test.go, also against the \[local\] tools of internal/mcp/coverage.toml)
- `internal/api/`
  v1 HTTP transport over internal/core: mux, middleware, query grammar, Problem mapping, bundled openapi.json, /mcp (key, body limit, Error shape around internal/mcp), /skill and discovery;
  conformance test against docs/openapi.yaml
- `internal/mcp/`
  MCP server over internal/core (go-sdk): NewServer builds one connection's server, served stateless over Streamable HTTP by Handler and over stdio by `agentfeedback mcp`;
  six tools answering with the REST bodies, strict argument decoding, the /mcp/{project} preset, server instructions from internal/skillgen;
  mounted by internal/api;
  coverage.toml maps every OpenAPI operation, parameter and body property to a tool and argument, or lists it with a reason (checked by coverage\_test.go), its \[transports\] table names both transports, which coverage\_test.go checks register the same tools, its \[local\] table lists the session tools only stdio registers (Config.Sessions), each mapped to a `sessions` subcommand and its flags,
  and its \[local\_arguments\] table the stdio-only arguments of a shared tool (submit\_feedback's context\_from and ordinal, Config.ContextFrom), mapped to `submit` flags;
  NewRelay builds the remote-mode stdio server from a remote /mcp's tools/list plus the same local tools and arguments
- `internal/core/`
  v1 service, no net/http: create with identity and dedupe, get, list, marks, redaction, stats, export, import and restore of format 2, meta;
  typed problems
- `internal/store/`
  SQLite for the v1 API: open + pragmas + the application\_id stamp, the numbered migrations (forward-only), hand-written SQL, query plans pinned by a test
- `internal/ui/`
  the read-only loopback web pages of `agentfeedback ui`: its own handler (Host, Origin, launch token, GET only), html/template views and static assets by go:embed;
  queue and stats read through pkg/client, sessions directly through local internal/sessions in both modes
- `internal/harness/`
  harness wiring for install and uninstall: the adapter registry (one entry per harness, with its verification record and its user-level and project skill directories, which internal/sessions reads too), a byte-preserving JSON/JSONC editor, the Codex TOML block, the marked rule section in global instruction files, backups, atomic writes and the install.json manifest
- `internal/detect/`
  the hook's rule, no net/http: each harness's hook payload parsed into an event (never a file it names), per-session failure counters in the cache directory under a file lock, the nudge thresholds, the note text (under 600 bytes) and each harness's output form
- `internal/report/`
  the checkup report: validation against schemas/checkup-report.v1.json (santhosh-tekuri/jsonschema; pkg/schema is the submission engine and does not apply here), the grade from the label tables, and the one-file HTML page by html/template with its CSS, the share-card script and a hash-pinned CSP inline (assets/ by go:embed);
  every report string scrubbed by pkg/scrub;
  golden page in testdata/
- `internal/sessions/`
  session logs of the harnesses, read on demand:
  one reader per log format (Claude Code, Codex, Copilot CLI, Gemini CLI, omp, OpenCode), the labelled corpus test, the \[collect\] policy per session before a log is opened, states and watermarks in the data-directory database, the bounded scrubbed digest, the read-only capped transcript of whole sessions with their recorded rules (transcript\_view.go;
  the edit tools per harness in edit\_tools.go), the skill inventory and each session's skills\_used (skills.go), Locate and Key for submit --context-from
- `internal/localmode/`
  the local-mode target: the v1 API handler in-process over a core.Service on the data-directory database, served to pkg/client through its transport seam;
  no /mcp, metrics or health routes;
  MCPServer builds the stdio MCP server over the same service
- `internal/skillgen/`
  skill generator: source/ (skill.json plus one Markdown fragment per teaching point) rendered into skill-md, agents-md, cursor, prompt (curl), prompt-powershell and mcp;
  source/docs.json and the reference files rendered into the docs skill;
  source/plugin.json and source/icon.png (the listing icon) rendered into the agent-plugin bundle and the marketplace root;
  `skill render`
- `pkg/schema/`
  v1 schema engine: embedded schemas compiled at init, the x- keywords, guide validation, the text and date-time rules
- `pkg/envelope/`
  v1 decoder: token-stream parse (spellings, duplicates, UTF-8 repair), inference table, normalisation order, guide and recommended checks;
  the content\_hash member set
- `pkg/canonjson/`
  v1 canonical JSON writer on the write path's JSON tree and its SHA-256;
  identity hashes and stored bytes are written with it
- `pkg/client/`
  v1 client transport: both auth headers, no redirects, the retry table, the spool in the data directory (spool/, rejected/ beside it, every entry bound to its destination, retention), outcome lines and exit codes, the owner-only client.jsonl in the cache directory;
  `Do` and `Stream` for every other route (`APIError`, `TransportError`)
- `pkg/scrub/`
  known secret formats in text replaced with \[REDACTED:\<class>\] and counted per class: String, Tree (in place on the JSON tree), JSON (token level, spellings kept);
  used by submit --scrub and INGEST\_SCRUB
- `pkg/collect/`
  client context collection: project, machine and harness groups (git metadata with or without git, env allow-list looked up by name), deny\_paths/opt-in narrowing, repository .agentfeedback.toml that may only narrow
- `infra/agentfeedback/`
  compose stacks (local build, image-based deploy) and .env.example
- `scripts/`
  gate.sh (the step runner behind `just ci`), in-container.sh (runs a command in the gate toolchain image), live-harness.sh (the live Claude Code check), e2e.sh (live v1 contract suite: every openapi.yaml operation, fails on an uncovered one), gate-e2e.sh, deploy.sh, release.sh (the release step behind `just release`), eval-cluster.py (live cluster.py calibration;
  discloses report text), playbooks.py (the playbook gate: routes through both install playbooks, the Verify condition of each step, `check`, `list`, `run`), check-docs.py (the docs gate: links, anchors, route tables, the checked writing rules),
  check-comments.py and commentcheck/ (the comment gate: no prose comment in a Python, shell or JavaScript program, and in a Go file), contract-check.py (the contract gate's checks, api.md examples included)
- `references.go`
  embeds the docs, schemas, OpenAPI document and install playbooks for the docs skill, and skills/agentfeedback-triage/ for install (go:embed cannot reach the root from internal/)
- `.goreleaser.yaml`
  release build: six archives, install.sh asset, SHA256SUMS over both (docs/releases.md)
- `AGENT-INSTALL.md`
  client install playbook for agents: one command, one verification, one JSON outcome per step
- `AGENT-INSTALL-STACK.md`
  stack install playbook for agents: server and client on one machine;
  includes AGENT-INSTALL.md by step number
- `llms.txt`
  index for agents: raw URLs of both playbooks, docs/openapi.yaml, the schemas and docs/api.md
- `skills/agentfeedback/`
  submission skill: SKILL.md generated from internal/skillgen/source, and scripts/install.sh, which installs the release binary (copied as-is into a harness; no tests inside)
- `skills/agentfeedback-docs/`
  reference skill for integrators and operators, generated by `skill render docs` (installed by `install --docs`)
- `plugins/agentfeedback/`
  Agent Plugins bundle (plugin.json, .claude-plugin/plugin.json, .claude-plugin/icon.png, skills/agentfeedback/), generated by `skill render marketplace`;
  no mcp.json: `skill render agent-plugin --server URL` adds one for a single server
- `.claude-plugin/marketplace.json`
  Claude Code marketplace listing plugins/agentfeedback/, generated by `skill render marketplace`
- `.agents/plugins/marketplace.json`
  Codex marketplace listing plugins/agentfeedback/, generated by `skill render marketplace`
- `skills/agentfeedback-triage/`
  processor skill on the agentfeedback CLI or its stdio MCP tools (SKILL.md routing to seven playbooks/, fix-it-session.md starting from the session logs on an empty queue; skill-checkup.md judging sampled sessions with four rubrics and a binary-computed local report; optional scripts/cluster.py + reference/clustering.md);
  embedded by references.go, installed by `install` and `init` (`--with-triage`, on by default)
- `tests/skill/`
  hermetic tests: run-tests.sh for install.sh (offline fixture release), test\_cluster.py for cluster.py (no requests), triage-playbooks.py runs every triage playbook's bash blocks against a throwaway server and again in local mode, the fix-it session's start over fixture sessions per harness, and the skill checkup's CLI flow and stdio MCP calls with separate report-example validation
- `tests/playbooks/`
  test\_playbooks.py for scripts/playbooks.py (stub playbooks, no Docker);
  Dockerfile of the gate's clean machine (systemd, users stack and client)
- `tests/docs/`
  test\_check\_docs.py for scripts/check-docs.py (fixture trees, and one run on this repository);
  test\_api\_examples.py for contract-check.py's api.md example check (inline OpenAPI document)
- `tests/ci/`
  Dockerfile of the gate toolchain image: the Go toolchain go.mod pins, Node, uv, just, shellcheck and the Claude Code CLI;
  base images pinned by digest, CLIs by version
- `tests/gate/`
  test\_gate.sh: the self-test of scripts/gate.sh with a fake step table
- `tests/live/`
  claude-code.sh, the live harness check's assertions (run by scripts/live-harness.sh)
- `tests/plugins/`
  opencode-v2.test.mjs: the OpenCode 2 plugin against a fake ctx under node --test, run by internal/harness TestOpenCodeV2PluginNode (skipped without node)
- `docs/`
  api.md (narrative of the v1 contract, one example per operation, JSON bodies checked), openapi.yaml (the v1 contract; embed.go makes it a Go package for internal/api), operate.md,
  harnesses.md (the wiring; its harness table is generated from the registry of internal/harness), issues.md (canonical issues of a hosted server), develop.md, security.md,
  sessions.md (the session logs: commands, states, digest format), session-stores.md (each harness's store and reader), releases.md;
  recipes/ holds http-curl.md and http-powershell.md, the prompt forms rendered by `just skills`;
  integrations/ holds the hub submission guides (clawhub.md, hermes.md, nanoclaw.md);
  contributing/ holds the docs for whoever changes this repository (writing.md: the writing rules)
- `schemas/`
  JSON Schema 2020-12: the submission envelope and the kind schemas (friction, review);
  embed.go makes them a Go package for pkg/schema;
  integrations.v1.json, the schema of integrations.json (repository data, not embedded by pkg/schema);
  checkup-report.v1.json, the checkup report `agentfeedback report` reads (local data, embedded for internal/report, not loaded by pkg/schema);
  both exempt from the openapi.yaml reference check
- `integrations.json`
  the list of integrations (harness adapters, platforms, hubs) with their status, validated by schemas/integrations.v1.json;
  the README Integrations table is generated from it
- `integrations/`
  the files submitted to hub catalogs: the Hermes plugin-catalog entry and optional-mcps manifest, the NanoClaw template
- `conformance/`
  the executable contract: decode fixtures, hash vectors, identity/export/import scenarios, the warning list, independent Python checks and Go consumers (README inside)

Go toolchain and module versions are pinned in `go.mod`.
Tools: `just`, `git`, `python3` and Docker on Linux, rootful and without user-namespace remapping (`just ci-full` and `just box` run in containers as your uid, and the uid mapping assumes container uid equals host uid; `scripts/in-container.sh` refuses anything else; buildx for the image); everything else those call is in the toolchain image (`tests/ci/Dockerfile`).
`just ci` runs on the host and needs `go`, `shellcheck` and `jq` there; `just ci-host` and the other bare recipes also need `uv` and `npx`.
GoReleaser at the version [releases.md](releases.md) pins, for the release step only, which also builds and pushes the image.

## Commands

```bash
just ci             # local merge gate: build, lint, unit tests, renders, docs, one PASS or FAIL line per step and a summary as the last line; hosted Actions only publishes packages and smoke-checks them
just ci <step>...   # the named steps only, such as just ci docs comments, between the toolchain, gate and tree steps; not the whole merge gate
just ci-full        # the release gate: ci-host inside the toolchain container, live-harness, then nix-check; just release runs it
just box <recipe|command> [args]  # run a recipe or a command inside the toolchain container: just box test, just box go test ./pkg/client; just box -- <command> for a command named like a recipe
just live-harness   # the real Claude Code CLI against this tree's binary in a network-less container (tests/live/claude-code.sh)
just nix-check      # build and verify the Nix package version in a native-architecture Linux container
just ci-host        # just ci, then the heavy gates, on the machine it runs on (ci-full runs it in the container): bare on the host for debugging only
just check          # gofmt, go vet, go mod tidy, build — the pre-commit gate
just staticcheck    # staticcheck at the version pinned in the justfile
just build-all      # CGO_ENABLED=0 cross-compile for linux, darwin, windows × amd64, arm64 into dist/<os>-<arch>/
just test           # go test -race -count=1 ./...  (SQLite on temp files; no services needed)
just fuzz           # go test -fuzz=FuzzDecode -fuzztime=30s ./pkg/envelope: the decoder on top of its seed corpus (every fixture body)
just skills         # regenerate the checked-in skill renders: skills/agentfeedback/SKILL.md from internal/skillgen/source, skills/agentfeedback-docs/ from the reference files, the plugin bundle, both marketplace manifests and docs/recipes/
just e2e            # live contract suite against a fresh `serve` on a temporary database (scripts/gate-e2e.sh, port 18080, E2E_ADDR overrides)
just e2e-local      # the client commands in local mode against a temporary data directory, no server process (scripts/gate-local.sh)
just run-local      # serve on 127.0.0.1:8090 with a database in ./local/
just playbooks <tag> [github|tree|<release-dir>]  # both install playbooks in a clean Linux container (Docker, privileged for systemd); `just release` runs it
just docker-build                             # the image from source, tagged agentfeedback (the published image comes from the release step)
just release-check <tag> <title> <notes.md>   # every release precondition and a snapshot build; publishes nothing
just release <tag> <title> <notes.md>         # publish a release (maintainers; releases.md)
bash scripts/e2e.sh <API_KEY> [BASE_URL]      # live v1 contract suite against a running service; creates rows
bash tests/skill/run-tests.sh                 # install.sh against an offline fixture release
python3 tests/skill/test_cluster.py           # cluster.py: disclosure boundaries and failure handling, no requests
python3 tests/skill/triage-playbooks.py        # triage playbooks: structure and required rules, every bash block against a throwaway server and in local mode, the fix-it session start per harness over the CLI and the stdio MCP tools (needs bin/ from just check)
python3 scripts/playbooks.py check            # the playbooks' structure: one command, Verify and JSON Outcome per routed or excluded step, no unrouted sh block
python3 scripts/playbooks.py list             # the extracted commands in run order with the human's answers filled in; nothing runs
python3 scripts/playbooks.py --help           # the AF_PLAYBOOK_* inputs
python3 tests/playbooks/test_playbooks.py     # the extractor's tests
just contract                                 # contract gate: the three commands below
uv run --locked --script tests/docs/test_api_examples.py  # the api.md example check's tests
uv run --locked --script scripts/contract-check.py   # schemas valid 2020-12, every example validates, fixtures agree with conformance/reference
npx --yes @redocly/cli@2.65.1 lint docs/openapi.yaml # OpenAPI lint (recommended ruleset, redocly.yaml)
python3 conformance/reference/fixtures.py     # the fixtures alone, no dependencies
just docs-check                               # links, anchors, the route tables and the checked writing rules of docs/contributing/writing.md (scripts/check-docs.py)
just comment-check                            # no prose comment in a program: rule 15 of docs/contributing/writing.md (scripts/commentcheck for Go, scripts/check-comments.py for Python, shell and JavaScript)
shellcheck -x -P SCRIPTDIR skills/*/scripts/*.sh tests/skill/*.sh
shellcheck -x scripts/*.sh tests/live/*.sh tests/gate/*.sh     # the repository scripts, release.sh included
python3 scripts/eval-cluster.py <export.ndjson> <labels.json> --allow-repo <remote>... [--live]   # cluster.py calibration
```

`go test ./pkg/envelope -run '^TestDecodeDifferential$' -count=1` compares over 1,000 deterministic raw bodies against the independent Python decoder: status, warning multisets and canonical stored bytes.
It covers duplicate members, moves, wraps, coercions, malformed UTF-8 and rejected JSON.
The test runs with `just test` (and `just ci`) when `python3` is available; otherwise it skips.
Comparison failures print the seed, case and raw body; replay one with `-run '^TestDecodeDifferential$/seed_66/case_4$'`.
Resolve disagreements against the contract and retain a conformance fixture before changing either implementation.

### Nix package checks

`just nix-check` builds the flake and runs `version` in a pinned Nix Docker image without installing Nix on the host.
It also runs in `just ci-full`.
The check fails if `vendorHash` is stale and Nix prints the expected hash.
After changing dependencies, set `vendorHash` in `flake.nix` to `pkgs.lib.fakeHash`, run the check, copy the reported `got: sha256-...` value into the flake, and rerun.
Stage new source files first: Git flakes include tracked files only, never ignored local credentials.

The flake uses Go 1.27 explicitly; nixpkgs' default Go may be older than `go.mod`.
To upgrade nixpkgs, change its revision in `flake.nix`, then run `nix flake update` to record that revision in `flake.lock`.
The package build runs the `cmd/agentfeedback` tests.
The container check exercises its native Linux architecture only.
On macOS with Nix installed, run `nix build` and `nix run . -- version` natively; the Linux container check does not verify Darwin execution.

## Rules that are not visible in the code

- **CLI routing.**
  Flags follow the command, except `-h`/`--help`, bare `--json` (JSON help), and `--version` (an alias for `version`).
  `--version --json` is identical to `version --json`; other trailing arguments use the version command's normal parser and usage errors.
  `-v`, `-V` and `-version` are not aliases.
- **An API change is a six-artifact change**, in one commit:
  `internal/` code, the contract files, `scripts/e2e.sh`, the CLI in `cmd/agentfeedback/` (with `coverage.toml`), the skill (its source in `internal/skillgen/source/` when the commands an agent runs change, and `skills/agentfeedback/scripts/install.sh` with `tests/skill/run-tests.sh` when the release assets change), and the playbooks `AGENT-INSTALL.md` and `AGENT-INSTALL-STACK.md` when a command,
  flag, route or outcome they quote changes.
  Any other change that alters one of those (the CLI, `internal/harness`, `install.sh`, the release assets) updates both playbooks in the same commit too; renumbering a step of `AGENT-INSTALL.md` updates the stack playbook, which runs client steps by number.
  Renumbering, adding or removing a playbook step updates the routes or the exclusions in `scripts/playbooks.py` (`playbooks.py check` fails on a step either names but the playbook lacks, and on an `sh` block neither covers), and a new human question gets its `AF_PLAYBOOK_*` input there.
  Adding, moving or renaming a document `llms.txt` lists updates it in the same commit.
  Producers build their calls from the contract without reading the code.
  `scripts/e2e.sh` fails on any `docs/openapi.yaml` operation it does not exercise, so a new route needs its check in the same commit.
- **Write-once payloads.**
  After insert only the processing fields (`processed_at`, `verdict`, `resolution`, `ref`, `processed_by`) change, and a redaction replaces the payload with its tombstone.
  Never add an update path for content; a correction is a new submission.
- **The contract is files first.**
  `docs/openapi.yaml`, `schemas/` and `conformance/` are the normative v1 contract; Go code and any second implementation follow them, never the reverse.
  A contract change edits those files and the fixtures in the same commit, and `just contract` must stay green.
  Fixtures are written by hand from the contract and checked against `conformance/reference/`; a disagreement is settled by reading the contract, never by regenerating a fixture from an implementation.
  `serve` implements `docs/openapi.yaml`; [api.md](api.md) is its narrative, and its examples are checked against it by `just contract`.
- **One implementation of the contract's text and schema rules.**
  `pkg/schema` owns trimming, token normalisation, byte truncation, date-time parsing, RFC 6901 escaping and the x- keywords, and it works on the JSON tree the decoder produces (`map[string]any`, `[]any`, `string`, `json.Number`, `bool`, `nil`; numbers keep their spelling).
  The decoder, the CLI and the HTTP layer call it and never re-implement a rule.
  Its tests read `conformance/` directly; a fixture change is a test change.
- **Hash forms are frozen.**
  `content_hash` is the SHA-256 of the canonical JSON of the identity members; `conformance/hash/` pins it and `pkg/envelope` and `internal/core` run every vector.
  Changing it turns every stored row into a replay mismatch.
- **Migrations are forward-only and append-only.**
  New numbered file under `internal/store/migrations/`, applied in one transaction, version recorded in `schema_version`.
  A binary that meets a newer schema refuses to start, and so does one that meets a database without the `application_id` stamp `Open` writes before the first migration (a database of the previous major version, which is not migrated: start from a new `DATABASE_PATH`).
- **Payloads pass through as raw JSON.**
  Never decode a stored payload into `map[string]any` on the way out; it changes large integers.
- **Metrics labels are bounded.**
  Route pattern, allow-listed method, status code.
  Never a raw path, never client input.
- **Docs are written for agents first.**
  The index of every doc is [README.md](README.md); the numbered writing rules and where a new doc goes are in `docs/contributing/writing.md`, and `just docs-check` enforces the rules marked checked there.
- **Skill renders are generated.**
  `skills/agentfeedback/SKILL.md` is the `skill-md` render of `internal/skillgen/source/`; edit the fragments, run `just skills`, and commit both.
  `skills/agentfeedback-docs/` is the `docs` render of `docs/*.md`, `docs/recipes/*.md`, `docs/openapi.yaml`, `schemas/` and `AGENT-INSTALL*.md`, so a change to any of those files needs `just skills` and the render committed in the same commit.
  `plugins/agentfeedback/`, `.claude-plugin/marketplace.json` and `.agents/plugins/marketplace.json` are the `marketplace` render of `internal/skillgen/source/` and `skills/agentfeedback/scripts/install.sh`; `just skills` regenerates them and they are committed with their source.
  Every embedded document is copied as-is into the docs skill under `references/`, so its relative links stay inside that set (`docs/`, `schemas/`, the install playbooks); name any other repository file as a path in backticks.
  `just docs-check` checks the rendered copies too.
  `docs/recipes/http-curl.md` and `docs/recipes/http-powershell.md` are the `prompt` and `prompt-powershell` renders; `GET /skill?format=prompt` serves the curl one with the server's URL, `scripts/e2e.sh` runs its bash blocks, and the docs skill embeds both (`just skills` writes them and rebuilds before rendering it).
  Text outside a `<!-- only: … -->` block reaches every form; the prompt forms assume nothing but HTTP and a shell, and no checked-in render names a server URL.
- **The integrations list is data.**
  `integrations.json` is the list of integrations; the root test (`go test . -run 'TestIntegrations'`) validates it against `schemas/integrations.v1.json`, generates the README table from it (`-update` rewrites it), checks that the adapter entries mirror the harness registry's verification record, and checks the hub artifacts under `integrations/` against their catalogs' rules.
  `schemas/integrations.v1.json` describes repository data, not the API, and is exempt from the `docs/openapi.yaml` reference check.
- **Skill directories are copied as-is into harnesses.**
  No tests or tooling inside `skills/*/`; tests live in `tests/skill/`.
  Their scripts carry no prose comments, like every program here (`docs/contributing/writing.md#the-rules`, rule 15).
- **The code carries no prose comments.**
  A reason lives in the package's file under `docs/implementation-rules/`, and the code site that must keep the rule cites the section with a comment that is only the path and the anchor.
  When you add a rule, write it there first, then cite it; when you rename a section, repoint its citations in the same commit, or `just docs-check` fails.
  `just comment-check` fails any other comment; what it leaves alone (tool directives, a script's usage docstring, configuration files, fixtures) is listed under rule 15.
- **The source-build context is bounded by `.dockerignore`.**
  The `source` stage of the `Dockerfile` (`just docker-build`, the local Compose stack) runs `COPY ./ ./`, so everything the context admits reaches the builder and its cache.
  Local build output, worktrees, agent-harness settings, planning directories, env files at any depth, deployment settings and databases stay out; the runtime stage copies only the binary.
  Files the build embeds with `go:embed` sit under otherwise excluded trees (`docs/`, `skills/`) and are re-included one by one, so a new or moved embed needs its own exception.
  Release images use the `prebuilt` path with GoReleaser's own context.
  After a change to an embed, the `Dockerfile` or `.dockerignore`, run `just docker-build` and then `docker run --rm agentfeedback version`; the build fails when an embed pattern matches nothing in the context.
  No gate does this automatically.
- **Clustering changes are measured.**
  Changing `cluster.py`'s instructions, criteria, threshold or batching means rerunning `scripts/eval-cluster.py` and updating the calibration section of `skills/agentfeedback-triage/reference/clustering.md` (the one dated statement a skill carries).
  Ship a prompt change only when the eval supports it.
  The eval discloses report text: it needs the queue owner's approval for every exact remote (`--allow-repo`), and without `--live` it only lists what would be sent.
- **Triage is user-invoked only.**
  Keep `disable-model-invocation: true` and a description that forbids loading it from phrasing about the queue.
- **Checkups are read-only until closing approval.**
  The opening interview approves scope and provider disclosure, not instruction edits.
  Sample newest-first within the agreed per-skill cap; expose shortages and evidence limits rather than widening scope.
  Use logged rules first, current files only when rules were not recorded.
  The agent supplies four rubric labels and span-citing reasons; `agentfeedback report` computes the grade.
  Only failing labels support findings, and instruction changes must pass the existing instruction bar.
  Full proposed files, diffs and reports stay in the cache until the user selects edits.
  No checkup watermark, session mark, stored grade or new API; MCP has no inventory or report tool.
  Keep these rules and the report example covered by `tests/skill/triage-playbooks.py`.
- **Two gate tiers.**
  `just ci` is the fast merge gate and runs on the host, by the maintainer's choice: agents get feedback in seconds rather than minutes, at the cost that it runs with the host's tools and can read the host's files.
  `just ci-full` is the release gate (`just release` runs it; run it before a deploy).
  Everything else that starts a server, a client or a harness is in `ci-full`.
- **The heavy gates touch nothing outside the repository and Docker.**
  Run them as `just ci-full` or `just box <recipe>`, never as a bare recipe:
  `just ci-full` and `just box` run in the toolchain container (`scripts/in-container.sh`), with the repository mounted read-write at its own path, the git directories read-only, `.private/`, `.kitchen/`, `.claude/` and `.env` files hidden, HOME and `/tmp` a tmpfs, caches in the per-uid volume `agentfeedback-ci-cache-<uid>`, no host configuration, credential or socket and no published port.
  The network stays open for module and tool downloads, so a gate still runs code fetched at run time (staticcheck, redocly, Go modules) with write access to the checkout.
  A gate that runs a client or a harness gives it a fresh HOME and XDG directories and an empty environment (`env -i`).
  A check against a real harness runs in a network-less container from the same image, as `just live-harness` does.
  Exceptions that run on the host: `just ci`, `just ci-host` and the bare recipes (debugging only), `just playbooks`, which drives a privileged systemd container (not a boundary that protects the host) and stages the release in a host temporary directory, and the release step ([releases.md](releases.md)), which publishes with the maintainer's credentials.
  Pin every tool `tests/ci/Dockerfile` adds; the Debian packages are those of the base image's release.
  A changed Dockerfile is a new image tag, `AF_CI_IMAGE_REBUILD=1` rebuilds from fresh base layers, and `ci-host` fails when the image's Go differs from `go.mod`'s `toolchain`.
- **Compatibility.**
  Everything in API 1.0 keeps working.
  An added route, parameter or response member bumps the API minor in `docs/openapi.yaml`'s `info.version` and api.md's version line and "Changes" section; an added kind-payload member does not ([version axes](api.md#version-axes)).
  Anything that changes or removes one is a major release.
  A server change that breaks older clients also raises `core.ClientMinVersion`, which `/api/v1/meta` serves as `client.min_version`.

## Verification before you are done

`just ci` is the merge gate: the twelve steps below, in this order, on the host, stopping at the first failure.
`just ci-full` is the release gate: the `ci-host` recipe (all of `just ci`, then items 13 to 16) inside the toolchain container, then the live harness check (item 17) in a network-less container, then the Nix package check (item 18) in a Nix container.
Run a single recipe or command in the toolchain container with `just box <recipe|command>`.
The hosted package-publishing workflow and its registry smoke checks are the only exception to local CI: `just ci` green on the tree that is merged is the merge gate, `just ci-full` green on the tagged commit is the release gate, and the image is built and published by the release step ([releases.md](releases.md)).

`just ci` prints one `PASS` or `FAIL` line per step with its seconds, and writes the step's whole output to `bin/gate/<step>.log`.
On a failure it prints the command that failed, where the step runs several, the lines Go marks as failures, the last 40 lines of that log, and a `hint:` line.
The last line is the summary, `just ci: all 12 steps passed` or `just ci: FAILED at <step> (...)`, and it names what was left out because `claude`, `node` or `npm` is not on `PATH`.
A test that skips itself for another reason shows only in the step's log.
`just ci <step>...` runs the named steps between `toolchain`, `gate` and `tree`, which always run, and its summary says that it is not the whole gate.

The steps of `just ci`:

1. `toolchain`: `go`, `just`, `python3`, `shellcheck` and `jq` are on `PATH`, and the Go toolchain is the `toolchain` line of `go.mod`.
   Unless `GOTOOLCHAIN` is set, the runner sets it to that line, so a newer `go` on the host downloads and runs the pinned one.
2. `gate`: `bash tests/gate/test_gate.sh`, the runner's self-test with a fake step table.
3. `check`: `just check` (gofmt, go vet, go mod tidy, build) clean, and it rewrote no file: commit what it changed.
4. `staticcheck`: `just staticcheck` clean.
5. `renders`: no generated render has uncommitted edits, `just skills` leaves every checked-in render unchanged (the skills, the plugin bundle, both marketplace manifests, `docs/recipes/`), and `claude plugin validate --strict` passes on `plugins/agentfeedback` and the repository root (skipped with a note when `claude` is not on the host's PATH).
6. `test`: `go test -race -count=1 ./...` green, which includes the CLI and MCP coverage checks (`cmd/agentfeedback/coverage.toml`, `internal/mcp/coverage.toml`): an API change that leaves either stale fails here; and the root integration tests (`integrations.json`, the README table, the hub artifacts);
   and the generated OpenCode 2 plugin under `node --test` (`tests/plugins/`, skipped when `node` is not on `PATH`).
7. `skills`: `just build`, then `shellcheck -x -P SCRIPTDIR skills/*/scripts/*.sh tests/skill/*.sh`.
   Then the skill tests: `bash tests/skill/run-tests.sh`, `python3 tests/skill/test_cluster.py`, `python3 tests/skill/triage-playbooks.py`.
8. `playbooks`: the playbook extractor and structure, `python3 tests/playbooks/test_playbooks.py` and `python3 scripts/playbooks.py check`.
9. `scripts`: `shellcheck -x scripts/*.sh tests/live/*.sh tests/gate/*.sh`.
   Packaging behavior: `python3 -m unittest discover -s tests/packaging`, including Homebrew release URL/checksum and platform-selector validation (the launcher tests are skipped when `node` is not on `PATH`, the packed recovery test when `npm` is not).
10. `docs`: `just docs-check`: every relative link and `#anchor` in every Markdown file resolves, rendered copies included, and the `README.md` and `AGENTS.md` route tables name every document (every `.md` file under `docs/`, `docs/openapi.yaml`, both install playbooks, `llms.txt`).
    The checked writing rules of `docs/contributing/writing.md#the-rules` hold too: the line and table-row caps, the opening, a contents table that links every section of a doc of 20,000 bytes or more, the 60,000-byte cap of a doc and the 8,000-byte cap of `AGENTS.md`,
    every doc reachable from the index, no ticket key in a file, and every doc path and anchor cited from a file resolving (`scripts/check-docs.py` and its tests).
    The files are those git tracks or would track; `docs/contributing/writing.md#the-rules` names what each check leaves out.
11. `comments`: `just comment-check`, no Go, Python, shell or JavaScript file holds a prose comment (rule 15; `scripts/commentcheck`, `scripts/check-comments.py` and their tests).
12. `tree`: no step changed the tree.

`just ci-full` adds:

13. `just build-all` builds every platform.
14. `just fuzz`: the decoder on its seed corpus for 30 s.
    A crash it finds is committed under `pkg/envelope/testdata/fuzz/FuzzDecode/` as a regression seed beside the fix.
15. `just e2e`: builds, serves on a temporary database, runs `scripts/e2e.sh`, which fails on an `openapi.yaml` operation it does not exercise and runs the curl recipe's bash blocks; then `just e2e-local`: the client commands in local mode against a temporary data directory, no server process.
16. `just contract`: the schemas are valid 2020-12, every example in them, in `docs/openapi.yaml` and in [api.md](api.md) validates (an api.md example is the fenced block after an `<!-- example: <operationId> ... -->` marker, and every operation has one;
    `tests/docs/test_api_examples.py` tests that check), the fixtures agree with `conformance/reference/`, the plugin manifest and the rendered mcp.json validate against the vendored Agent Plugins 1.0.0 schemas (`internal/skillgen/testdata/agent-plugins/`), and the OpenAPI lint.
    Then no gate changed the tree.
17. `just live-harness`: the real Claude Code CLI installs, lists and uninstalls the MCP entry, skill and hooks, and runs the installed hooks on fixture payloads, with `CLAUDE_CONFIG_DIR` unset and set to `~/.claude`.
18. `just nix-check`: the Nix package builds and runs `version` in a pinned Nix image ([Nix package checks](#nix-package-checks)).

Outside `just ci`, run before landing when the change calls for it:

- `schemas/`, `docs/openapi.yaml`, `conformance/`, an api.md example or the plugin manifest changed: `just box contract`.

- A playbook command, the CLI or `install.sh` changed: the playbook gate, `just playbooks <tag> tree` (any release tag at or above the client's minimum version, built from the working tree; Docker), which runs every routed step as a non-root user in a clean Debian container with systemd and fails on a non-zero exit or a Verify condition that does not hold.
  The human's answers come from `AF_PLAYBOOK_*` variables (`python3 scripts/playbooks.py --help` lists them); unset is no, and the step that needs the answer is reported skipped.
  Steps that need a third-party CLI (client 2.4 and 2.5, stack S6) are checked for structure only; the release's paste check covers them.
  `just release` runs it against the local build before the tag is pushed; `just playbooks <tag>` checks a published release.
- A `go:embed` added or moved, or `Dockerfile` or `.dockerignore` changed: `just docker-build`.

A change that adds a gate adds it, and its entry in the list above, in the same commit: a fast check is a step in `scripts/gate.sh` with its hint, and anything that starts a server, a client or a harness, or takes more than a few seconds, goes to the `ci-host` recipe in the `justfile`.

## Release

Every delivered change ships in a release, which a maintainer cuts when they decide; versioning rules and steps are in [releases.md](releases.md).
