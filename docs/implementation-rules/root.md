# Implementation rules: Repository root

The rules the code of the root package keeps that the code does not show, each with its reason.
Read the section you need before you change the Go files at the repository root (`references.go`, `integrations_test.go`); a comment in that code that holds only this file's path and an anchor cites a section here.

## Embedded reference files

- **Only `internal/skillgen` imports the root `agentfeedback` package.**
  The package exists only because the files it embeds live at the repository root and `go:embed` cannot reach a parent directory; nothing else should import it.
  Embedding them makes a binary render the docs skill from exactly the docs, schemas, OpenAPI document and playbooks it was built with.
- **A reference file in a new subdirectory of `docs/` or `schemas/` needs its own pattern in the `go:embed` lines of `references.go`.**
  `TestReferencesCoverEveryFile` fails on a reference file the patterns miss.
- **`docs/implementation-rules/` and `docs/contributing/` are not embedded.**
  Their files are for whoever changes this repository, and the docs skill is for integrators and operators: embedding them would add their rows to that skill's reference list and their bytes to every binary.
  The test skips both directories, and an embedded doc names a file in them by a code-span path, never by a link, because a link out of the copied set does not resolve in the skill.

## Integration checks

- **The root integration tests compile every schema with every schema file added under its own `$id`.**
  Nothing is fetched over the network during the test.
- **The NanoClaw hub files are checked in two places: the Go test applies the templates repository's checks, and `scripts/contract-check.py` validates the two files against the Agent Plugins schemas.**
