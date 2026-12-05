# Implementation rules: internal/core

The rules the code of `internal/core` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/core`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Package boundary

- **`internal/core` owns every rule of the v1 service; `internal/api` and the MCP tools only adapt it.**
  Every JSON request body (create, mark, batch mark, import) reaches core as bytes and core decodes it.
  Query-style parameters reach core typed (ints, bools, parsed times); core validates their ranges and exclusivity and normalises tokens with `pkg/schema`.
  A client-caused error is a `*Problem` carrying the contract's status and error code; any other error is internal, and the transport maps `Problem.Status` itself.
- **A store error of a saturated writer (`SQLITE_BUSY` after the busy timeout) is `503 unavailable`; the transport adds `Retry-After: 1`.**
  Applies in `storeErr` and `writeError`.
- **`internal/core` stays transport-neutral: `net/http` is never in its dependency closure.**
  `TestNoNetHTTP` fails when `go list -deps` of the package names `net/http`.

## Create

- **`Create` reads the clock only after its write transaction holds the write lock.**
  A concurrent create that committed while this request waited then cannot look future-dated.
- **A unique-constraint failure in `Create` can only be a `uid` collision.**
  The `(kind, key)` and hash lookups ran in the same `BEGIN IMMEDIATE` transaction.

## Import

- **Import rebuilds the envelope with an inferred `kind` left out.**
  The decoder then infers it again, exactly as create did, so the stored row matches.
- **Export, import and export again yield byte-equal record lines for every accepted fixture and hash vector.**
  The decoder is idempotent on its own output; number spellings, hashes and the inferred `kind` survive.
  `TestFixturesRoundTrip` and `TestRoundTripReproducers` hold this.

## Filters

- **`kind`, `harness`, `category`, `fix_status`, `verdict` and `exclude_kind` filters are normalised as tokens; `key`, `machine`, `model`, `project` and `origin` match exactly.**
  A token parameter empty after normalisation is 400.
- **`List` and `Stats` share one filter mapping (`storeFilter`), so the stats and the list count the same rows for any filter.**
  `TestStatsAgreeWithList` checks it on random filters.

## Record encoding

- **Get, list and export serialise a record through one encoder (`Record.AppendJSON`), so they agree byte for byte.**
  The members follow the order of the `Submission` properties in `docs/openapi.yaml`.
- **`Marshal` and the record encoder never HTML-escape `<`, `>` or `&`.**

## Meta

- **The member limits `Meta` reports are read from the compiled envelope schema, where the decoder reads them too.**
  The reported limits and the enforced limits then cannot drift.
- **`ClientMinVersion` names the first 4.0.0 pre-release, not 4.0.0.**
  Semver ranks `4.0.0-rc.N` below `4.0.0`, and every 4.0.0 pre-release speaks API 1.0.
