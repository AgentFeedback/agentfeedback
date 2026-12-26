# Implementation rules: index

One file per package or script directory: the rules its code keeps that the code does not show, each with its reason.
Read the file of the package you are about to change, and only the section you need.
The code carries no prose comments ([rule 15](../contributing/writing.md#the-rules)): a reason lives here, and the code cites it with a comment that is only a path and an anchor, such as `// docs/implementation-rules/internal-store.md#binding-json`, which `just docs-check` resolves.
A rule that holds across the whole system is in [invariants.md](../contributing/invariants.md), and a rule of the change process in [develop.md](../develop.md#rules-that-are-not-visible-in-the-code), not here.

| File | Read when |
|---|---|
| [root.md](root.md) | You change the Go files at the repository root (`references.go`, `integrations_test.go`) |
| [cmd-agentfeedback.md](cmd-agentfeedback.md) | You change `cmd/agentfeedback` |
| [internal-api.md](internal-api.md) | You change `internal/api` |
| [internal-capture.md](internal-capture.md) | You change `internal/capture` |
| [internal-core.md](internal-core.md) | You change `internal/core` |
| [internal-detect.md](internal-detect.md) | You change `internal/detect` |
| [internal-harness.md](internal-harness.md) | You change `internal/harness` |
| [internal-localmode.md](internal-localmode.md) | You change `internal/localmode` |
| [internal-mcp.md](internal-mcp.md) | You change `internal/mcp` |
| [internal-report.md](internal-report.md) | You change `internal/report` |
| [internal-sessions.md](internal-sessions.md) | You change `internal/sessions` |
| [internal-skillgen.md](internal-skillgen.md) | You change `internal/skillgen` |
| [internal-store.md](internal-store.md) | You change `internal/store` |
| [internal-ui.md](internal-ui.md) | You change `internal/ui` |
| [pkg-canonjson.md](pkg-canonjson.md) | You change `pkg/canonjson` |
| [pkg-client.md](pkg-client.md) | You change `pkg/client` |
| [pkg-collect.md](pkg-collect.md) | You change `pkg/collect` |
| [pkg-envelope.md](pkg-envelope.md) | You change `pkg/envelope` |
| [pkg-schema.md](pkg-schema.md) | You change `pkg/schema` |
| [pkg-scrub.md](pkg-scrub.md) | You change `pkg/scrub` |
| [docs.md](docs.md) | You change `docs/embed.go` |
| [schemas.md](schemas.md) | You change `schemas/embed.go` |
| [scripts.md](scripts.md) | You change a script under `scripts/` |
| [skills-agentfeedback-scripts.md](skills-agentfeedback-scripts.md) | You change the shipped `install.sh` |
| [skills-agentfeedback-triage-scripts.md](skills-agentfeedback-triage-scripts.md) | You change the triage helper `cluster.py` |
| [tests.md](tests.md) | You change a harness or test script under `tests/` |

## Adding a rule

- **State the rule in bold, then its reason on the next lines**, under the section of the thing it governs; open a section when none fits.
- **Cite it from the code site that must keep it** with a pointer comment, so the next reader of that code learns the rule exists.
- **Rename a section and repoint its citations in the same commit**; the gate fails a citation whose anchor is gone.
- **A file of 20,000 bytes or more opens with a contents table, and none passes 60,000 bytes**, as [rule 6](../contributing/writing.md#the-rules) says.
