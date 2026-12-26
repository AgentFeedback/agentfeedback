# Decisions

The standing choices a later reader would question: what was chosen, why, what was rejected, what it costs and whose call it was.
Read it when you wonder why something is the way it is, and before you propose a structural change: a rejected alternative comes back only with new evidence.
An entry states the choice in force; when a choice is replaced its entry is rewritten in place, and git keeps what it said.

| Decision | Read when |
|---|---|
| [Stored content has no update path](#stored-content-has-no-update-path) | You want a report to be editable |
| [The contract is OpenAPI, schemas and fixtures, not prose statements](#the-contract-is-openapi-schemas-and-fixtures-not-prose-statements) | You want to describe an interface in a doc |
| [The merge gate is local and runs on the host](#the-merge-gate-is-local-and-runs-on-the-host) | You want hosted CI, pull requests or a containerised merge gate |
| [Every doc is current: no status line, no archive](#every-doc-is-current-no-status-line-no-archive) | You want to keep a superseded doc |
| [Decisions are standing and undated](#decisions-are-standing-and-undated) | You want a dated decision log |
| [A rule is cited by path and anchor, not by a number](#a-rule-is-cited-by-path-and-anchor-not-by-a-number) | You want numbered identifiers for invariants or contracts |
| [A doc is at most 60,000 bytes, and release notes do not count](#a-doc-is-at-most-60000-bytes-and-release-notes-do-not-count) | A doc reaches the cap |
| [No gate looks for history wording](#no-gate-looks-for-history-wording) | You want a phrase check for "previously" and its like |

## Adding a decision

- **Write the entry in the commit that makes the choice**, when it is a choice between options that a reader of the code or the docs would question: a new component, dependency or convention, or an obvious alternative turned down.
- **The heading is the decision as a full sentence**, so the contents table reads as a summary and a search for its words finds it.
- **The body is What, Why, then Rejected, Accepted and Whose call where they apply.**
  "Rejected" stops the same alternative from being proposed again; "Accepted" records a known cost, so it is not reported later as a discovery.
- **A reason has one home.**
  A rule that already states its reason is linked, not repeated, and the reason for a rule that binds one package stays beside that rule in [implementation-rules/](../implementation-rules/README.md).
- **A choice marked as the maintainer's call is not reopened by an agent**: bring the new evidence to the maintainer.
- A question nobody has settled is a ticket whose title starts with `Investigate:` ([develop.md](../develop.md#tickets)), not an entry here.

## Stored content has no update path

- **What:** a record's content is never edited after insert; a correction is a new submission, and a redaction replaces content with a tombstone ([invariants.md](invariants.md#content-is-write-once)).
- **Why:** replay detection, deduplication and import rest on stored content not changing, as the invariant explains, and with no update path there is no versioning, no edit conflict and no audit trail of edits to build.
- **Rejected:** a route or a command that edits a stored report.
- **Whose call:** the maintainer's.

## The contract is OpenAPI, schemas and fixtures, not prose statements

- **What:** `docs/openapi.yaml`, `schemas/` and `conformance/` are the contract ([invariants.md](invariants.md#the-contract-is-files-first)); `docs/api.md` is its narrative, with examples a gate checks.
- **Why:** a machine reads them: `just contract` validates the schemas and every example, the Go packages run the fixtures, and a second implementation can run the same fixtures unchanged.
- **Rejected:** interface statements in prose, numbered and limited in size, as the home of the contract.
  They would be a second copy of what the fixtures already pin.

## The merge gate is local and runs on the host

- **What:** `just ci`, green on the tree that is pushed, is the merge gate.
  Nothing runs before a merge on a server and there is no pull request; the hosted workflow only publishes packages and smoke-checks them.
  The heavy gates run in a container, as `just ci-full`, for a release ([develop.md](../develop.md#two-gate-tiers)).
- **Why:** an agent runs the merge gate on every change, so it has to answer fast: it builds and starts no container, and the heavy checks wait for the release gate, unless a change touches what one of them guards ([develop.md](../develop.md#verification-before-you-are-done)).
- **Accepted:** the gate runs with the host's tools and can read the host's files, and nothing on a server enforces it.
- **Whose call:** the maintainer's.

## Every doc is current: no status line, no archive

- **What and why:** [rule 4 of writing.md](writing.md#the-rules).
- **Rejected:** a `Status:` line at the top of every doc, and an archive directory hidden from search for material that stopped being true.

## Decisions are standing and undated

- **What:** this doc holds the choices in force, one heading each, and a replaced choice is rewritten where it stands.
- **Why:** a reader wants the choice in force and its reason, not the sequence that led to it; a dated log is history kept in the tree, which [rule 13 of writing.md](writing.md#the-rules) leaves to git.
- **Rejected:** a dated log with one file per month, in which a superseded entry stays and a newer one overrides it.
- **Whose call:** the maintainer's.

## A rule is cited by path and anchor, not by a number

- **What:** code and docs cite a rule as `docs/<path>.md#<anchor>` ([rules 7 and 15 of writing.md](writing.md#the-rules)).
- **Why:** the docs gate already resolves every such citation, so a heading cannot be renamed while something still cites it.
  A second naming scheme would need its own checks for uniqueness and retirement to give the same guarantee.
- **Rejected:** numbered identifiers for invariants, interface statements and design decisions.
- **Accepted:** a heading that code cites cannot be reworded without touching that code.
  The pointer check reads the delivery sidecar, `.agents/skills/deliver-ticket/deliver-ticket.yaml`, and no other file under the vendored `.agents/skills/`.

## A doc is at most 60,000 bytes, and release notes do not count

- **What:** [rule 6 of writing.md](writing.md#the-rules): a contents table from 20,000 bytes, a split at 60,000.
  For `docs/releases.md` both limits count the part before the first version heading.
- **Why:** a contents table lets a reader pick a section, and it does not stop a doc from growing past what a reader can load.
  The notes of a version are the project's published record: they only grow, and a reader opens one version.
- **Rejected:** a ratchet file that lists oversized docs and lets them only shrink; no doc is over the cap, so there is no debt for it to hold.
- **Accepted:** a doc near the cap is split before it can grow.
- **Whose call:** the limits are the maintainer's.

## No gate looks for history wording

- **What:** the docs gate enforces "no history" ([rule 13 of writing.md](writing.md#the-rules)) through ticket keys only.
- **Why:** the words such a check would look for also occur in correct statements about the present, such as "previously known paths", and a gate never forces correct content to change.
- **Rejected:** a check for phrases such as "previously", "used to" and "since" followed by a year.
