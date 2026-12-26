# AgentFeedback docs: index

Every doc of this repository, with when to read it.
Read it when you look for a doc.
The rules the docs are written by, and where a new doc goes, are in `docs/contributing/writing.md`.

## The docs

| Doc | Read when |
|---|---|
| [`AGENT-INSTALL.md`](../AGENT-INSTALL.md) | You are an agent asked to install the client and wire it into a harness |
| [`AGENT-INSTALL-STACK.md`](../AGENT-INSTALL-STACK.md) | You are an agent asked to install the server and the client on one machine |
| [operate.md](operate.md) | You run AgentFeedback: local mode, a server, configuration, backup, restore, upgrade, uninstall |
| [harnesses.md](harnesses.md) | You wire a coding-agent harness, check or remove its wiring, or need what install writes and why it refused |
| [issues.md](issues.md) | You rank or remediate the canonical issues of a hosted server with `agentfeedback issues` |
| [sessions.md](sessions.md) | You turn past coding-agent sessions into feedback: the commands, states and formats |
| [session-stores.md](session-stores.md) | A harness's sessions are missing or misread, or you change a session reader |
| [api.md](api.md) | You call the HTTP API of a server, or change its narrative |
| [openapi.yaml](openapi.yaml) | You need the contract itself: every route, parameter and body |
| [recipes/http-curl.md](recipes/http-curl.md), [recipes/http-powershell.md](recipes/http-powershell.md) | You file a report over HTTP from a shell, without the binary; generated, never edited by hand |
| [security.md](security.md) | You assess the trust boundary, or change what the client collects, reads or writes |
| [develop.md](develop.md) | You change the service, the client, a skill or a gate: layout, commands, the change workflow, the rules of the change process, verification, tickets |
| [releases.md](releases.md) | You cut, verify or recover a release, or need the notes of a version |
| [integrations/clawhub.md](integrations/clawhub.md), [integrations/hermes.md](integrations/hermes.md), [integrations/nanoclaw.md](integrations/nanoclaw.md) | You submit AgentFeedback to that platform's catalog |
| `docs/implementation-rules/README.md` | You change a package or a script: its rules that the code does not show, each with its reason, one file per package |
| `docs/contributing/writing.md` | You write, move or split a doc, or a gate message cites a writing rule |
| `docs/contributing/invariants.md` | You change code: what must stay true across the whole system, each rule with what rests on it |
| `docs/contributing/decisions.md` | You wonder why something is the way it is, or propose a structural change |
| `README.md` | You meet the project: what it is, how to start, where to get it, the integrations |
| `AGENTS.md` | You are an agent about to change this repository; it is the only instruction file |
| `conformance/README.md` | You implement or change what a server does with bodies, identity, exports and imports |
| `scripts/npm/README.md` | You change the page the npm package shows |

The skills (`skills/`, their sources in `internal/skillgen/source/`) are prompts shipped into harnesses, not docs: the writing rules do not bind them, and their own gates are in [develop.md](develop.md#verification-before-you-are-done).
`skills/agentfeedback-docs/references/` is a generated copy of the docs; `.ignore` keeps it and `plugins/` out of a default `rg` search, and naming the path searches them.

## Writing docs

The numbered rules and their style are in `docs/contributing/writing.md#the-rules`, and where a new doc goes in `docs/contributing/writing.md#where-new-docs-go`.
