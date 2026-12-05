# Implementation rules: tests

The rules the code of `tests/` keeps that the code does not show, each with its reason.
Read the section you need before you change a harness or test script under `tests/`; a comment in that code that holds only this file's path and an anchor cites a section here.

## live/claude-code.sh

- **Claude loading the skill, or acting on the note, needs a model session and is not checked.**
- **The detached sweep child is exercised for real, including ownership handoff and completion.**
- **The OSS server has no capture API, so the repeat run restores enabled consent with `--keep-markers` without changing the run records.**
  The repeat must exercise delayed delivery, not the unsupported path.

## skill/run-tests.sh

- **The fixture release carries archives for linux and darwin on both architectures.**
  The host's own platform is then always present, on macOS and Linux alike.
- **The suite refuses to run when `agentfeedback` is already on the `PATH` it uses.**
  Every case would otherwise short-circuit to "already installed".

## plugins/opencode-v2.test.mjs

- **The opencode-v2 plugin delivers nothing for a session whose directory it cannot look up.**
  A hook run without a cwd would consume the pending note undelivered.

## skill/triage-playbooks.py

- **The instruction bar is stated in one triage page and linked from `model-struggles.md`, never copied (`bar_problems`).**
- **The checkup run exercises the commands with synthetic inputs, not model sampling or rubric decisions (`run_checkup`).**
  A tool error alone does not establish an avoidable detour or an instruction gap, so the synthetic filing input is not a model finding.
- **`checkout_instructions` snapshots the real checkout's instruction and skill markdown, never cached proposals.**
- **The checkup fixture seeds a pre-existing digest and mark.**
  Without them the assertion that watermarks do not change would be vacuous.
- **Session triage skips `cursor`.**
  Its capture is storage-only and has no semantic digest for this workflow.
- **The same report filed through the CLI and through MCP from the same span is the same row.**
- **The checkup's synthetic proposal input (`proposed-AGENTS.md`, `proposed.diff`) is written independently and deliberately left out of the unjudged report (`run_checkup`).**
