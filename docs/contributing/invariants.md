# Invariants

What must stay true across the whole system, whatever else changes, and what rests on each rule where that is recorded.
Read it before you change code; a change that breaks one is a change of design, which the maintainer decides and which lands with its entry in [decisions.md](decisions.md).
A rule that binds one package is in that package's file under [implementation-rules/](../implementation-rules/README.md), and a rule of the change process is in [develop.md](../develop.md#rules-that-are-not-visible-in-the-code).

| Invariant | Read when |
|---|---|
| [Content is write-once](#content-is-write-once) | You touch what a stored record holds, or add a route that changes one |
| [The contract is files first](#the-contract-is-files-first) | You change a route, a schema, a fixture or what a server does with a body |
| [One implementation of the contract's text and schema rules](#one-implementation-of-the-contracts-text-and-schema-rules) | You trim, normalise, truncate or validate a value anywhere |
| [Hash forms are frozen](#hash-forms-are-frozen) | You touch identity, canonical JSON or `content_hash` |
| [Migrations are forward-only and append-only](#migrations-are-forward-only-and-append-only) | You change the database schema |
| [Payloads pass through as raw JSON](#payloads-pass-through-as-raw-json) | You read a stored payload on its way out |
| [Metrics labels are bounded](#metrics-labels-are-bounded) | You add a metric or a label |
| [API 1.0 keeps working](#api-10-keeps-working) | You add, change or remove a route, a parameter or a response member |
| [The trust boundary](#the-trust-boundary) | You change what the client reads, writes, runs or sends, or how stored text is used |

## Content is write-once

- **After insert only the processing fields (`processed_at`, `verdict`, `resolution`, `ref`, `processed_by`) change, and a redaction replaces the payload with its tombstone.**
  Never add an update path for content; a correction is a new submission.
  A redaction removes `summary` and `context` too and keeps the record's `content_hash`, so a keyed replay of a redacted record still finds it ([api.md](../api.md#redact)).
- *What rests on it:* a record's `content_hash` is computed once, from its identity members ([api.md](../api.md#submissions)).
  A keyed replay and the keyless duplicate window compare the hash of what arrives with the stored one ([api.md](../api.md#submissions)), and an import recomputes the hash of each ordinary record and refuses a line whose hash differs, while a tombstone keeps its exported hash ([api.md](../api.md#import)).
  If an identity member could change after insert, either the stored hash would follow it and a replay of the original would become a `replay_mismatch`, or the hash would stay and an honest export would be refused on import.
- The choice to offer no edit at all is in [decisions.md](decisions.md#stored-content-has-no-update-path).

## The contract is files first

- **`docs/openapi.yaml`, `schemas/` and `conformance/` are the normative v1 contract; Go code and any second implementation follow them, never the reverse.**
  A contract change edits those files and the fixtures in the same commit, and the contract gate, `just box contract`, must stay green.
  Fixtures are written by hand from the contract and checked against `conformance/reference/`; a disagreement is settled by reading the contract, never by regenerating a fixture from an implementation.
  `serve` implements `docs/openapi.yaml`; [api.md](../api.md) is its narrative, and its examples are checked against it by `just contract`.
- *What rests on it:* producers build their calls from the contract without reading the code.
- Who must follow a contract change is in [develop.md](../develop.md#a-change-reaches-every-consumer).

## One implementation of the contract's text and schema rules

- **`pkg/schema` owns trimming, token normalisation, byte truncation, date-time parsing, RFC 6901 escaping and the x- keywords, and it works on the JSON tree the decoder produces (`map[string]any`, `[]any`, `string`, `json.Number`, `bool`, `nil`; numbers keep their spelling).**
  The decoder, the CLI and the HTTP layer call it and never re-implement a rule.
  Its tests read `conformance/` directly; a fixture change is a test change.

## Hash forms are frozen

- **`content_hash` is the SHA-256 of the canonical JSON of the identity members; `conformance/hash/` pins it and `pkg/envelope` and `internal/core` run every vector.**
  Changing it turns every stored row into a replay mismatch.

## Migrations are forward-only and append-only

- **A schema change is a new numbered file under `internal/store/migrations/`, applied in one transaction, with its version recorded in `schema_version`.**
  A binary that meets a newer schema refuses to start, and so does one that meets a database without the `application_id` stamp `Open` writes before the first migration (a database of the previous major version, which is not migrated: start from a new `DATABASE_PATH`).
- How `Open` tells the cases apart is in [internal-store.md](../implementation-rules/internal-store.md#opening-and-migrating).

## Payloads pass through as raw JSON

- **Never decode a stored payload into `map[string]any` on the way out; it changes large integers.**

## Metrics labels are bounded

- **A metric label takes its values from a set the code bounds: the route pattern, an allow-listed method, the status code, or a fixed list of constants such as the outcome of a create; never a raw path, never client input.**
  A scanner then cannot create unbounded metric series ([internal-api.md](../implementation-rules/internal-api.md#middleware-logging-and-metrics)).

## API 1.0 keeps working

- **Everything in API 1.0 keeps working.**
  An added route, parameter or response member bumps the API minor in `docs/openapi.yaml`'s `info.version` and api.md's version line and "Changes" section; an added kind-payload member does not ([version axes](../api.md#version-axes)).
  Anything that changes or removes one is a major release.
  A server change that breaks older clients also raises `core.ClientMinVersion`, which `/api/v1/meta` serves as `client.min_version`.

## The trust boundary

- **Every statement of [security.md](../security.md) binds every change**: the hosts the client contacts, what it reads, writes and runs, where a key may appear, what leaves the machine, and how stored text is treated.
  A change that makes a statement false changes that statement in the same commit, and every change answers the [questions of security.md](../security.md#questions-every-change-answers) before it is done.
