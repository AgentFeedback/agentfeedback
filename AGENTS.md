# AgentFeedback: working in this repo

Asked to install this?
Read [`AGENT-INSTALL.md`](AGENT-INSTALL.md) (client) or [`AGENT-INSTALL-STACK.md`](AGENT-INSTALL-STACK.md) (server and client).
Both describe release 4.0.0 and later.

Go + SQLite HTTP service that stores write-once feedback from AI coding agents (frictions, review runs, events) plus three skills: `agentfeedback` (submit/read on the `agentfeedback` CLI, installed everywhere), `agentfeedback-triage` (process the queue on the `agentfeedback` CLI plus an optional Python helper;
user-invoked only) and `agentfeedback-docs` (generated reference docs, schemas and OpenAPI document for integrators and operators; `skill render docs`).
Harness-neutral: this is the only agent instructions file (no `CLAUDE.md` or `GEMINI.md`); Claude Code loads it when no `CLAUDE.md` exists.

Design records live in a private location; if `.kitchen/` is present in this checkout, read `.kitchen/AGENTS.md` first.

Contributor skills are versioned under `.agents/skills/plane-cli/` and `.agents/skills/deliver-ticket/` (including its project sidecar); relative links under `.claude/skills/` expose the same copies to Claude Code.
These are development workflows, not skills shipped by the product installer.
A fresh clone needs no private planning files.
Work is tracked in Plane (project keys `AFOSS-<n>`).
Install `plane-cli` separately at the exact version its skill supports, and configure your own authorized connection; credentials and instance URLs are never bundled.
Delivery also needs the tools listed in `docs/develop.md`, plus `jq` and `gh`.
The multi-model review skill is optional: delivery supports harness reviewers.

This file is for agents **changing this repo**.
To **use** AgentFeedback, read the [README](README.md): the binary, `agentfeedback init` and the generated [`agentfeedback` skill](skills/agentfeedback/SKILL.md), or [`docs/api.md`](docs/api.md) for raw HTTP.
`main` describes release 4.0.0 and later; the documents of an earlier release are at its tag.

## Route by task

| Task | Go to |
|---|---|
| Change service or client code | [`docs/develop.md`](docs/develop.md): layout, commands, invisible rules, verification; then the package's file in [`docs/implementation-rules/`](docs/implementation-rules/README.md): its rules and their reasons, which the code cites and does not repeat |
| Change the API | [`docs/openapi.yaml`](docs/openapi.yaml), `schemas/` and `conformance/` are the contract, [`docs/api.md`](docs/api.md) its narrative; six artifacts move in one commit (see develop.md) |
| Change a skill or its scripts | `internal/skillgen/source/` or `skills/<name>/scripts/`, then the skill gates in [`docs/develop.md`](docs/develop.md#verification-before-you-are-done); [`docs/recipes/http-curl.md`](docs/recipes/http-curl.md) and [`docs/recipes/http-powershell.md`](docs/recipes/http-powershell.md) are generated from the same source |
| Change the session readers | [`docs/session-stores.md`](docs/session-stores.md): each harness's store and reader; [`docs/sessions.md`](docs/sessions.md): the commands, states and formats |
| Change the install playbooks or the agent index | [`AGENT-INSTALL.md`](AGENT-INSTALL.md), [`AGENT-INSTALL-STACK.md`](AGENT-INSTALL-STACK.md), [`llms.txt`](llms.txt); the artifact rule in develop.md |
| Change what the client collects, reads or writes | [`docs/security.md`](docs/security.md) states it; keep it true |
| Change the integrations list or a hub artifact | `integrations.json`, `schemas/integrations.v1.json`, `integrations/`, [`docs/integrations/clawhub.md`](docs/integrations/clawhub.md), [`docs/integrations/hermes.md`](docs/integrations/hermes.md), [`docs/integrations/nanoclaw.md`](docs/integrations/nanoclaw.md); regenerate the README table with `just box go test . -run TestIntegrationsTable -update` |
| Change docs | [`docs/README.md`](docs/README.md): the index; [`docs/contributing/writing.md`](docs/contributing/writing.md): the numbered writing rules and where a new doc goes; `just docs-check` enforces them and keeps the [README](README.md) route table and this one true |
| Run, deploy, back up, migrate, wire a harness, process canonical issues | [`docs/operate.md`](docs/operate.md); wiring in [`docs/harnesses.md`](docs/harnesses.md), issues in [`docs/issues.md`](docs/issues.md) |
| Release | [`docs/releases.md`](docs/releases.md) |

## Before you change anything

Read [`docs/develop.md`](docs/develop.md): the commands, the rules that are not visible in the code, and the verification gates live there and only there.
The code carries no prose comments: a comment that is only a doc path and an anchor cites the section that holds the reason, and `just comment-check` fails any other comment ([rule 15](docs/contributing/writing.md#the-rules)).
Every delivered change lands in a `vMAJOR.MINOR.PATCH` release, which a maintainer cuts when they decide ([`docs/releases.md`](docs/releases.md)).

## Reading the docs and their history

Outside tables and fenced blocks no line of a doc is longer than 400 characters and each holds one sentence, so a search returns the sentences that matter: search first, then read a long doc's contents table and one section.
`.ignore` keeps the generated copies (`skills/agentfeedback-docs/references/`, `plugins/`) out of a default `rg` search; name the path to search them.
`git blame --ignore-revs-file .git-blame-ignore-revs -C -C <file>` reads through the commits that only reformatted the docs.
