# Develop AgentFeedback

How to change the service and the skills, verify, and release: the layout, the commands, the change workflow, the rules of the change process and the gates.
Read `docs/contributing/invariants.md` before you change code, and [api.md](api.md) first if the change touches the HTTP surface.

| Section | Read when |
|---|---|
| [Layout](#layout) | You look for the package, the script or the file a change belongs in, or set a machine up with the tools |
| [Commands](#commands) | You need the command for a build, a test, a gate or a render, or change the Nix package |
| [Change workflow](#change-workflow) | You start a change: what to read, what one commit carries, how it lands |
| [Rules that are not visible in the code](#rules-that-are-not-visible-in-the-code) | Your change touches what [follows a change](#a-change-reaches-every-consumer), [CLI routing](#cli-routing), [the docs](#docs-are-written-for-agents-first), [a generated render](#skill-renders-are-generated), [the integrations list](#the-integrations-list-is-data), [a skill directory](#skill-directories-are-copied-as-is-into-harnesses), [a comment](#the-code-carries-no-prose-comments), [the Docker build context](#the-source-build-context-is-bounded-by-dockerignore), [clustering](#clustering-changes-are-measured), [triage](#triage-is-user-invoked-only), [checkups](#checkups-are-read-only-until-closing-approval) or [the gates](#two-gate-tiers) and [what they may touch](#the-heavy-gates-touch-nothing-outside-the-repository-and-docker) |
| [Verification before you are done](#verification-before-you-are-done) | You are about to call a change done, a gate step failed, or you add a gate |
| [Review questions](#review-questions) | You review a change, your own included |
| [Tickets](#tickets) | You file, split or pick up work in the tracker, or need the contributor skills |
| [Release](#release) | You are asked to ship a change |

## Layout

The paths a change is routed to: what each is for, and the boundary to know before you change it.
The last column names the file under `docs/implementation-rules/` that holds the rules the path's code keeps and does not show; read it before you change that code.

| Path | What it holds | Rules |
|---|---|---|
| `cmd/agentfeedback/` | The one binary, server and client: arguments, prompts, output and exit codes over the packages below. API commands go through `pkg/client`, to a server or, with no URL configured, to `internal/localmode`. `coverage.toml` accounts for every operation, parameter and body property of the API. | `docs/implementation-rules/cmd-agentfeedback.md` |
| `internal/api/` | The HTTP transport of the v1 API over `internal/core`, and the HTTP mount of `internal/mcp`: routing, authentication, query grammar, error mapping. It holds no rule of the service. | `docs/implementation-rules/internal-api.md` |
| `internal/mcp/` | The MCP server over `internal/core`, one tool set for Streamable HTTP and stdio, and the stdio relay to a remote server. Authentication and the body limit belong to `internal/api`. `coverage.toml` accounts for every operation, parameter and body property of the API. | `docs/implementation-rules/internal-mcp.md` |
| `internal/core/` | The v1 service and every rule of it, over `internal/store`; HTTP and MCP only adapt it. Transport-neutral: no `net/http` in its dependencies. | `docs/implementation-rules/internal-core.md` |
| `internal/store/` | The SQLite database: opening, numbered migrations, and the SQL statements the service runs. It holds no business rule. | `docs/implementation-rules/internal-store.md` |
| `internal/ui/` | The read-only loopback web pages of `agentfeedback ui`, on a handler of their own, not `internal/api`. Queue and stats data comes through `pkg/client`, session status always from `internal/sessions` on this machine. | `docs/implementation-rules/internal-ui.md` |
| `internal/harness/` | The wiring `install` and `uninstall` write into coding-agent harnesses, and the manifest that records it. Its harness registry also feeds `internal/sessions` and the table in `docs/harnesses.md`. | `docs/implementation-rules/internal-harness.md` |
| `internal/detect/` | The rule behind `agentfeedback hook`: parse a harness's hook payload, count failures per session, decide on and render the note. It never opens a file the payload names. | `docs/implementation-rules/internal-detect.md` |
| `internal/report/` | The checkup report: validation, the computed grade and the HTML page. It compiles `schemas/checkup-report.v1.json` itself, because `pkg/schema` is for submissions only. | `docs/implementation-rules/internal-report.md` |
| `internal/sessions/` | The session logs harnesses keep on disk: one reader per log format, and the lists, digests, transcripts and states built on them. It sends nothing. | `docs/implementation-rules/internal-sessions.md` |
| `internal/capture/` | The upload of scrubbed sessions for `sessions push` and the automatic sweep, over `internal/sessions` and `pkg/client`. The only package that sends a transcript, and only while the server's policy permits it. | `docs/implementation-rules/internal-capture.md` |
| `internal/localmode/` | The local-mode target: the `internal/api` handler run in-process on the data-directory database, behind the transport of `pkg/client`, and the stdio MCP server over the same service. Nothing listens. | `docs/implementation-rules/internal-localmode.md` |
| `internal/skillgen/` | The generator of the submission guidance: `source/` rendered into every skill, prompt and MCP form, the docs skill, the plugin bundle and the marketplace manifests. Edit `source/`, never a render. | `docs/implementation-rules/internal-skillgen.md` |
| `pkg/schema/` | The v1 schema engine: the envelope and kind schemas compiled at init, and the one implementation of the contract's text, token and date-time rules. | `docs/implementation-rules/pkg-schema.md` |
| `pkg/envelope/` | The v1 decoder: a raw request body in, the stored envelope and its warnings out. The fixtures under `conformance/` pin it. | `docs/implementation-rules/pkg-envelope.md` |
| `pkg/canonjson/` | The canonical JSON writer and its SHA-256. Identity hashes and stored bytes are written with it, so its output is frozen. | `docs/implementation-rules/pkg-canonjson.md` |
| `pkg/client/` | The client transport: submissions with their retry table, spool and outcome lines, every other API route, and the onboarding calls. It never writes to stdout. | `docs/implementation-rules/pkg-client.md` |
| `pkg/scrub/` | The one set of rules that replaces known secret formats with `[REDACTED:<class>]`, for text and JSON. | `docs/implementation-rules/pkg-scrub.md` |
| `pkg/collect/` | The context a client submission carries (repository, machine, harness), and the `[collect]` policy that decides whether it may be collected. It opens no network connection. | `docs/implementation-rules/pkg-collect.md` |
| `infra/agentfeedback/` | The two Compose stacks, one built from source and one running a published image, and `.env.example`. The `.env` beside it holds the key and is never committed. | |
| `scripts/` | Gate, release, packaging and deploy scripts, mostly run through `just`. Entry points: `gate.sh`, `in-container.sh`, `release.sh`, `playbooks.py`, `check-docs.py`, `check-comments.py` with `commentcheck/`, `contract-check.py`, `e2e.sh`. `npm/` and `pypi/` hold launchers that ship. | `docs/implementation-rules/scripts.md` |
| `justfile` | The project's recipes: the gates, the renders, the image and the release. `just --list` names them. | |
| `Dockerfile` | The definition of the service image. By default it compiles the binary from source, for the local Compose stack and `just docker-build`; the release step passes it GoReleaser's prebuilt binaries. `.dockerignore` decides what a build from source sees. | |
| `flake.nix` | The Nix package of the binary, with `flake.lock`. Its `version` is set by hand for each release, because a Nix source archive carries no Git tag. | |
| `redocly.yaml` | The lint rules `just contract` applies to `docs/openapi.yaml`. | |
| `.github/workflows/publish.yml` | The one hosted workflow: after a release is published it publishes the npm and PyPI packages and smoke-checks them. Nothing else runs on GitHub. | |
| `references.go` | The root Go package: it embeds the reference files, the triage skill and `install.sh`, which `go:embed` cannot reach from `internal/`. Only `internal/skillgen` imports it. | `docs/implementation-rules/root.md` |
| `.goreleaser.yaml` | The release build, run through `just release`: archives, checksums, container image and Homebrew cask. The installer and the install playbooks rely on its asset names. | |
| `AGENT-INSTALL.md` | The client install playbook an agent follows: one command, one verification and one JSON outcome per step. `scripts/playbooks.py` and the stack playbook name its steps by number. | |
| `AGENT-INSTALL-STACK.md` | The install playbook for server and client on one machine. It runs client steps of `AGENT-INSTALL.md` by number. | |
| `llms.txt` | The index for agents outside the repository: raw URLs of the install playbooks, the API documents and the public schemas. | |
| `skills/agentfeedback/` | The submission skill. `SKILL.md` is generated from `internal/skillgen/source/`, never edited by hand; `scripts/install.sh`, which installs the release binary, is written by hand. Copied as-is into a harness: no tests or tooling inside. | `docs/implementation-rules/skills-agentfeedback-scripts.md` |
| `skills/agentfeedback-docs/` | The reference skill for integrators and operators, generated from the docs, the schemas and the install playbooks, never edited by hand. | |
| `plugins/agentfeedback/` | The Agent Plugins bundle that plugin marketplaces install, generated, never edited by hand. It carries no `mcp.json`, because no checked-in render names a server URL. | |
| `.claude-plugin/marketplace.json` | The Claude Code marketplace manifest for `plugins/agentfeedback/`, generated, never edited by hand. | |
| `.agents/plugins/marketplace.json` | The Codex marketplace manifest for `plugins/agentfeedback/`, generated, never edited by hand. | |
| `skills/agentfeedback-triage/` | The processor skill, written by hand: playbooks over the `agentfeedback` CLI or its stdio MCP tools, and an optional clustering helper. Embedded in the binary and copied as-is into a harness: no tests or tooling inside. | `docs/implementation-rules/skills-agentfeedback-triage-scripts.md` |
| `tests/skill/` | Tests of the shipped skills: `install.sh`, `cluster.py` and the triage playbooks. They reach no outside service; the triage run needs a built `bin/agentfeedback`. | `docs/implementation-rules/tests.md` |
| `tests/playbooks/` | Tests of `scripts/playbooks.py` on stub playbooks, without Docker, and the Dockerfile of the clean systemd machine in which the playbook gate runs the real ones. | `docs/implementation-rules/scripts.md#playbookspy` |
| `tests/packaging/` | Tests of the npm, PyPI and Homebrew packaging scripts under `scripts/`. | `docs/implementation-rules/scripts.md` |
| `tests/docs/` | Tests of `scripts/check-docs.py`, and of the api.md example check in `scripts/contract-check.py`. | `docs/implementation-rules/scripts.md#check-docspy` |
| `tests/comments/` | Tests of `scripts/check-comments.py`. Those of the Go checker sit beside it in `scripts/commentcheck/`. | `docs/implementation-rules/scripts.md#check-commentspy-and-commentcheck` |
| `tests/ci/` | The Dockerfile of the toolchain image `scripts/in-container.sh` runs the gates in. Its Go toolchain is the one `go.mod` pins; base images are pinned by digest and the Claude Code CLI by version. | |
| `tests/gate/` | The self-test of `scripts/gate.sh`, on fake step tables. | `docs/implementation-rules/scripts.md#gatesh` |
| `tests/live/` | What `scripts/live-harness.sh` runs against the real Claude Code CLI in a network-less container. | `docs/implementation-rules/tests.md` |
| `tests/plugins/` | The test of the generated OpenCode 2 plugin under `node --test`, run by a Go test in `internal/harness`. | `docs/implementation-rules/tests.md` |
| `docs/` | The documentation; `docs/README.md` is its index. `openapi.yaml` is the v1 contract, which `embed.go` hands to `internal/api`. `recipes/` is generated, never edited by hand. `implementation-rules/` and `contributing/` are for whoever changes this repository and are not embedded in the binary. | `docs/implementation-rules/docs.md` |
| `schemas/` | The JSON Schemas: the envelope and the kinds, part of the v1 contract and compiled by `pkg/schema`, and two for data outside the API, `integrations.json` and the checkup report. | `docs/implementation-rules/schemas.md` |
| `integrations.json` | The list of integrations and their status, as data. `integrations_test.go` generates the Integrations table of the README from it. | |
| `integrations/` | The files submitted to hub catalogs, one directory per hub. `docs/integrations/` says how to submit each. | |
| `conformance/` | The executable part of the v1 contract: hand-written fixtures and an independent Python reference. A fixture is never regenerated from an implementation. | |

Go toolchain and module versions are pinned in `go.mod`.
Tools: `just`, `git`, `python3` and Docker on Linux, rootful and without user-namespace remapping (`just ci-full` and `just box` run in containers as your uid, and the uid mapping assumes container uid equals host uid; `scripts/in-container.sh` refuses anything else; buildx for the image); everything else those call is in the toolchain image (`tests/ci/Dockerfile`).
`just ci` runs on the host and needs `go`, `shellcheck` and `jq` there; `just ci-host` and the other bare recipes also need `uv` and `npx`.
GoReleaser, at the version [releases.md](releases.md#versioning-and-publication) asks for, is needed for the release step only, which also builds and pushes the image.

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
E2E_API_KEY="$AGENT_FEEDBACK_API_KEY" bash scripts/e2e.sh [BASE_URL]   # live v1 contract suite against a running service; creates rows; the key comes from the environment, never from an argument of the script
bash tests/skill/run-tests.sh                 # install.sh against an offline fixture release
python3 tests/skill/test_cluster.py           # cluster.py: disclosure boundaries and failure handling, no requests
python3 tests/skill/triage-playbooks.py        # triage playbooks: structure and required rules, every bash block against a throwaway server and in local mode, the fix-it session start per harness over the CLI and the stdio MCP tools (needs bin/ from just check)
python3 scripts/playbooks.py check            # the playbooks' structure: one command, Verify and JSON Outcome per routed or excluded step, no unrouted sh block, no client step number in the stack playbook that the client playbook lacks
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

## Change workflow

1. **Read before you change.**
   `AGENTS.md` routes to the docs: `docs/contributing/invariants.md` says what must stay true, the section of this doc that the contents table names holds the rules of the change process, and the package's file under `docs/implementation-rules/` holds its own rules.
2. **Design in the docs first** when the change adds behaviour or structure.
   The doc states the design marked `[planned]`, and the commit that builds it removes the marker and corrects the text to what was built (rule 12 of `docs/contributing/writing.md`).
3. **One commit carries the whole change**: the code, its tests, the docs that describe it, the generated renders (`just skills`), every consumer the [table](#a-change-reaches-every-consumer) names, and the entry in `docs/contributing/decisions.md` when the change makes a choice a later reader would question.
4. **A rule the code must keep is written before it is cited.**
   It goes into the package's rules file with its reason, and the code site cites the section with a pointer comment ([The code carries no prose comments](#the-code-carries-no-prose-comments)).
5. **Verify** with [the gates](#verification-before-you-are-done): the steps the change can break while you work, the whole of `just ci` before it lands, and the checks outside it that the change calls for.
   Quote the gate's last line.
6. **Review** against the [review questions](#review-questions): a valid concern is addressed, and one that is not valid is answered with the reason.
7. **Land on `main`, one commit per ticket.**
   The branch is `<type>/<ticket>-<slug>` and the commit subject `<type>(<scope>): <summary> (<ticket>)`, the scope optional, with the types `feat`, `fix`, `docs`, `refactor`, `test` and `chore`; a change without a ticket leaves the ticket out of both.
   The body says what changed and why: the commit is where the history lives.
   There is no pull request and no hosted check before the merge ([Two gate tiers](#two-gate-tiers)), so `just ci` runs again when `main` moved under the branch.
8. **A release is separate.**
   Landing publishes nothing; a maintainer cuts the release ([Release](#release)).

## Rules that are not visible in the code

The rules of the change process: what a change carries with it, and how the generated files, the skills and the gates are kept.
What must stay true across the whole system is in `docs/contributing/invariants.md`, and a rule of one package is in its file under `docs/implementation-rules/`.

### A change reaches every consumer

A change to something others rely on is done when each consumer has it, in the same commit.
The last column names the gate step or the command that fails on a miss; "nothing" means that only a reviewer catches it, and so does a consumer the column does not name.

| You change | These follow | A miss fails |
|---|---|---|
| A route, a parameter or a body member of the API | The contract first: `docs/openapi.yaml`, `schemas/` and the fixtures under `conformance/`. Then the code under `internal/`, the operation's example in [api.md](api.md), the CLI in `cmd/agentfeedback/` with its `coverage.toml`, the MCP tools with `internal/mcp/coverage.toml`, the operation's check in `scripts/e2e.sh`, the skill source and the install playbooks where they quote the route, and the renders (`just skills`), which copy the contract and api.md. An added route, parameter or response member also bumps the API minor (`docs/contributing/invariants.md#api-10-keeps-working`) | `test` (both coverage checks, the conformance test of `internal/api`); `renders` (a stale copy); `just box contract` (the schemas, the fixtures, an operation without an api.md example); `just e2e` in the release gate (an operation `scripts/e2e.sh` does not exercise) |
| A command an agent runs, its flags, or what it prints | The skill's source in `internal/skillgen/source/` with its renders, the triage playbooks under `skills/agentfeedback-triage/`, and both install playbooks where they quote the command, the flag, the route or the outcome | `renders` (a stale render); `skills` (a triage playbook whose block fails); `just playbooks <tag> tree` (a playbook command or its Verify condition) |
| The CLI, `internal/harness` or `skills/agentfeedback/scripts/install.sh` | Both install playbooks; for `install.sh` also `tests/skill/run-tests.sh` | `skills` (`run-tests.sh`); `just playbooks <tag> tree` |
| The release assets: the name of an archive, or what `SHA256SUMS` lists | `.goreleaser.yaml`, the names that `skills/agentfeedback/scripts/install.sh` with `tests/skill/run-tests.sh`, `scripts/playbooks.py`, `scripts/package-release.py`, `scripts/release.sh`, `scripts/check-homebrew.py` and `.github/workflows/publish.yml` each hold, the asset list in [releases.md](releases.md#assets), the comparison command in [operate.md](operate.md), and both install playbooks | `just release-check` (the archives and `SHA256SUMS` of a snapshot build); nothing before that for a name one of those files still holds |
| A step of an install playbook: renumbered, added or removed | The routes or the exclusions in `scripts/playbooks.py`, the `AF_PLAYBOOK_*` input of a new human question there, and `AGENT-INSTALL-STACK.md`, which runs the client steps by number | `playbooks` (`playbooks.py check` fails on a step either names but the playbook lacks, on an `sh` block neither covers, and on a client step number in the prose of `AGENT-INSTALL-STACK.md` that `AGENT-INSTALL.md` lacks) |
| A harness adapter or its verification record | `integrations.json`, edited by hand; then the README table and the harness table of [harnesses.md](harnesses.md), each regenerated by its test with `-update` | `test` |
| A doc: added, moved or renamed, or a cited heading renamed | Every citation, the index, both route tables, `llms.txt` when it lists the doc, and the renders (`just skills`). A new subdirectory of `docs/` that ships in the binary needs its pattern in `references.go` and its exception in `.dockerignore` | `docs` (citations, index, route tables, a path `llms.txt` lists); `renders`; `test` (`TestReferencesCoverEveryFile`); nothing for `.dockerignore` short of `just docker-build` |
| A doc path or a heading that a released binary, an installed skill or a catalog listing cites | The path and the anchor stay: `docs/operate.md#wire-the-harnesses`, `docs/operate.md#canonical-issues`, `docs/sessions.md#harnesses` and `docs/sessions.md#antigravity` are such anchors, kept where they were with a sentence that names the new home (rule 7 of `docs/contributing/writing.md`). The site that publishes the docs follows at a release ([releases.md](releases.md#cutting-a-release), step 5) | `docs`, for the four anchors this row cites; nothing for one the repository does not cite |

### CLI routing

Flags follow the command, except `-h`/`--help`, bare `--json` (JSON help), and `--version` (an alias for `version`).
`--version --json` is identical to `version --json`; other trailing arguments use the version command's normal parser and usage errors.
`-v`, `-V` and `-version` are not aliases.

### Docs are written for agents first

The index of every doc is [README.md](README.md); the numbered writing rules and where a new doc goes are in `docs/contributing/writing.md`, and `just docs-check` enforces the rules marked checked there.

### Skill renders are generated

`skills/agentfeedback/SKILL.md` is the `skill-md` render of `internal/skillgen/source/`; edit the fragments, run `just skills`, and commit both.
`skills/agentfeedback-docs/` is the `docs` render of `docs/*.md`, `docs/recipes/*.md`, `docs/openapi.yaml`, `schemas/` and `AGENT-INSTALL*.md`, so a change to any of those files needs `just skills` and the render committed in the same commit.
`plugins/agentfeedback/`, `.claude-plugin/marketplace.json` and `.agents/plugins/marketplace.json` are the `marketplace` render of `internal/skillgen/source/` and `skills/agentfeedback/scripts/install.sh`; `just skills` regenerates them and they are committed with their source.
Every embedded document is copied as-is into the docs skill under `references/`, so its relative links stay inside that set (`docs/`, `schemas/`, the install playbooks); name any other repository file as a path in backticks.
`just docs-check` checks the rendered copies too.
`docs/recipes/http-curl.md` and `docs/recipes/http-powershell.md` are the `prompt` and `prompt-powershell` renders; `GET /skill?format=prompt` serves the curl one with the server's URL, `scripts/e2e.sh` runs its bash blocks, and the docs skill embeds both (`just skills` writes them and rebuilds before rendering it).
Text outside a `<!-- only: … -->` block reaches every form; the prompt forms assume nothing but HTTP and a shell, and no checked-in render names a server URL.

### The integrations list is data

`integrations.json` is the list of integrations; the root test (`go test . -run 'TestIntegrations'`) validates it against `schemas/integrations.v1.json`, generates the README table from it (`-update` rewrites it), checks that the adapter entries mirror the harness registry's verification record, and checks the hub artifacts under `integrations/` against their catalogs' rules.
`schemas/integrations.v1.json` describes repository data, not the API, and is exempt from the `docs/openapi.yaml` reference check.

### Skill directories are copied as-is into harnesses

No tests or tooling inside `skills/*/`; tests live in `tests/skill/`.
Their scripts carry no prose comments, like every program here (`docs/contributing/writing.md#the-rules`, rule 15).

### The code carries no prose comments

A reason lives in the package's file under `docs/implementation-rules/`, and the code site that must keep the rule cites the section with a comment that is only the path and the anchor.
When you add a rule, write it there first, then cite it; when you rename a section, repoint its citations in the same commit, or `just docs-check` fails.
`just comment-check` fails any other comment; what it leaves alone (tool directives, a script's usage docstring, configuration files, fixtures) is listed under rule 15.

### The source-build context is bounded by `.dockerignore`

The `source` stage of the `Dockerfile` (`just docker-build`, the local Compose stack) runs `COPY ./ ./`, so everything the context admits reaches the builder and its cache.
Local build output, worktrees, agent-harness settings, planning directories, env files at any depth, deployment settings and databases stay out; the runtime stage copies only the binary.
Files the build embeds with `go:embed` sit under otherwise excluded trees (`docs/`, `skills/`) and are re-included one by one, so a new or moved embed needs its own exception.
Release images use the `prebuilt` path with GoReleaser's own context.
After a change to an embed, the `Dockerfile` or `.dockerignore`, run `just docker-build` and then `docker run --rm agentfeedback version`; the build fails when an embed pattern matches nothing in the context.
No gate does this automatically.

### Clustering changes are measured

Changing `cluster.py`'s instructions, criteria, threshold or batching means rerunning `scripts/eval-cluster.py` and updating the calibration section of `skills/agentfeedback-triage/reference/clustering.md` (the one dated statement a skill carries).
Ship a prompt change only when the eval supports it.
The eval discloses report text: it needs the queue owner's approval for every exact remote (`--allow-repo`), and without `--live` it only lists what would be sent.

### Triage is user-invoked only

Keep `disable-model-invocation: true` and a description that forbids loading it from phrasing about the queue.

### Checkups are read-only until closing approval

The opening interview approves scope and provider disclosure, not instruction edits.
Sample newest-first within the agreed per-skill cap; expose shortages and evidence limits rather than widening scope.
Use logged rules first, current files only when rules were not recorded.
The agent supplies four rubric labels and span-citing reasons; `agentfeedback report` computes the grade.
Only failing labels support findings, and instruction changes must pass the existing instruction bar.
Full proposed files, diffs and reports stay in the cache until the user selects edits.
No checkup watermark, session mark, stored grade or new API; MCP has no inventory or report tool.
Keep these rules and the report example covered by `tests/skill/triage-playbooks.py`.

### Two gate tiers

`just ci` is the merge gate: the fast checks, on the host.
`just ci-full` is the release gate: `just release` runs it; run it yourself before a deploy.
The heavy checks are not in `just ci`: every platform's build, the fuzzer, the end-to-end suites, the contract gate, the live harness check and the Nix check.
They run in `ci-full`, and a change that touches what one of them guards runs it before it lands ([Verification before you are done](#verification-before-you-are-done)).
Why the merge gate runs on the host, and what that costs, is in `docs/contributing/decisions.md#the-merge-gate-is-local-and-runs-on-the-host`.

### The heavy gates touch nothing outside the repository and Docker

Run them as `just ci-full` or `just box <recipe>`, never as a bare recipe:
`just ci-full` and `just box` run in the toolchain container (`scripts/in-container.sh`), with the repository mounted read-write at its own path, the git directories read-only, `.private/`, `.kitchen/`, `.claude/` and `.env` files hidden, HOME and `/tmp` a tmpfs, caches in the per-uid volume `agentfeedback-ci-cache-<uid>`, no host configuration, credential or socket and no published port.
The network stays open for module and tool downloads, so a gate still runs code fetched at run time (staticcheck, redocly, Go modules) with write access to the checkout.
A gate that runs a client or a harness gives it a fresh HOME and XDG directories and an empty environment (`env -i`).
A check against a real harness runs in a network-less container from the same image, as `just live-harness` does.
Exceptions that run on the host: `just ci`, `just ci-host` and the bare recipes (debugging only), `just playbooks`, which drives a privileged systemd container (not a boundary that protects the host) and stages the release in a host temporary directory, and the release step ([releases.md](releases.md)), which publishes with the maintainer's credentials.
Pin every tool `tests/ci/Dockerfile` adds; the Debian packages are those of the base image's release.
A changed Dockerfile is a new image tag, `AF_CI_IMAGE_REBUILD=1` rebuilds from fresh base layers, and `ci-host` fails when the image's Go differs from `go.mod`'s `toolchain`.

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
10. `docs`: `just docs-check`: every relative link and `#anchor` in every Markdown file resolves, rendered copies included, the `README.md` and `AGENTS.md` route tables name every document (every `.md` file under `docs/`, `docs/openapi.yaml`, both install playbooks, `llms.txt`), and every raw `main` URL in `llms.txt` names a file the tree has.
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

## Review questions

The gates check form; a reviewer, the author included, answers these:

- Does the change keep every invariant of `docs/contributing/invariants.md`, and does it answer the questions of [security.md](security.md#questions-every-change-answers)?
- Did every consumer the [table](#a-change-reaches-every-consumer) names get the change?
- Would a test fail if the change's promise were broken in the most likely way?
- Is each new fact in one place, or did a second copy appear?
- Does each new pointer comment lead to the rule that explains that code, and not only to a heading that exists?
- Does the opening of each changed doc still say what the doc covers, and does its row in the index still hold?
- Is every `[planned]` that the change built removed, and is nothing unbuilt written as built?
- Did the change make a choice a later reader would question, and is it in `docs/contributing/decisions.md`?

## Tickets

Work is tracked in Plane, under the project key `AFOSS`: the repository holds the product, and the tracker holds the work.

- **No ticket key, owner, status or task list goes into a tracked file.**
  A key lives in the branch name and the commit subject, so `git log -S '<phrase>'` leads from a sentence to its commit and from there to the ticket (rule 13 of `docs/contributing/writing.md`).
- **A ticket links to the doc for the how and the why**, and never restates it.
- **A title is an imperative sentence that starts with its area**, such as `docs: split the harness wiring out of operate.md`.
- **A body has five parts**: Background (why, with the doc that holds the context), Work (what to do), Done when (conditions someone can observe), Read first (the exact doc sections) and Hints (traps and starting points).
- **A question nobody has settled is a ticket whose title starts with `Investigate:`.**
  Its findings go into the docs before a ticket that builds on them is cut.
- **A weakness accepted for a release is a ticket whose title starts with `Later:`**, not a blocker.
- **A follow-up found during work is filed**: one that lives only in a review comment is lost.

The contributor skills are versioned under `.agents/skills/plane-cli/` and `.agents/skills/deliver-ticket/`, the second with its project sidecar; relative links under `.claude/skills/` expose the same copies to Claude Code.
They are development workflows, not skills the product installer ships, and a fresh clone needs no private planning file.
Install `plane-cli` separately at the exact version its skill supports, and configure your own authorized connection; credentials and instance URLs are never bundled.
Delivery also needs the tools [Layout](#layout) lists, plus `jq` and `gh`.
The multi-model review skill is optional: delivery supports harness reviewers.

## Release

Every delivered change ships in a release, which a maintainer cuts when they decide; versioning rules and steps are in [releases.md](releases.md).
