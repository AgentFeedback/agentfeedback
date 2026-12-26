# Implementation rules: internal/store

The rules the code of `internal/store` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/store`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Package boundary and conventions

- **`internal/store` holds every statement that writes the database and every statement `serve` runs, and no business rule.**
  Identity decisions, warnings and status codes live in `internal/core`, which composes the store's queries inside one `Read` or `Write`.
  Outside it are two read-only probes of the data-directory database, the schema check in `internal/capture/sweep_cached.go` and the report count in `cmd/agentfeedback/localreports.go`, and the OpenCode readers in `internal/sessions`, which query OpenCode's database.
- **An optional text column is a Go string where `""` means SQL `NULL`.**
  An envelope member that is empty after normalisation is absent, so the empty string and `NULL` are one state; `nullText` maps it onto `NULL`.
  Nullable timestamps are `*int64` unix microseconds UTC.

## Binding JSON

- **JSON is bound as `TEXT`, never as a `[]byte` argument.**
  The driver stores a `[]byte` as a `BLOB`, which SQLite's JSON functions read as JSONB and reject.
  Applies in `jsonText`.

## The `q` search function

- **The `q` filter lower-cases through the registered SQL function `af_lower` (`schema.LowerSimple`), never through SQLite's `lower()` or `LIKE`.**
  `af_lower` applies the simple Unicode lower-case mapping the contract uses for tokens, so "case-insensitive" means the same thing in search as in normalisation; SQLite's own `lower()` and `LIKE` fold ASCII only.
  The simple mapping keeps `ß` as `ß` (never `ss`) and maps the Kelvin sign (U+212A) to ASCII `k`.
- **`af_lower` is registered once per process in `init`, before any pool opens.**
  The driver hands a registered function only to connections opened after the registration.
- **`af_lower` returns `NULL` for `NULL` and passes numbers through unchanged.**
  `instr()` on `NULL` yields `NULL`, so a `NULL` column never matches.
- **`qClause` casts its inputs to `BLOB` before calling `af_lower`.**
  A `BLOB` keeps embedded NUL bytes across the driver's scalar-function boundary; a `TEXT` input is passed as a C string and truncated at the first NUL.
- **`q` has no index, and no full-text index is added before a query pattern exists.**
  Another filter in the same request narrows the rows `q` scans.

## Connection pools and the write lock

- **`DB` keeps two pools: a single-connection writer whose transactions begin `IMMEDIATE`, and a small reader pool whose transactions stay deferred.**
  An `IMMEDIATE` write transaction takes the write lock up front, so it never fails with `SQLITE_BUSY` halfway through after taking a read snapshot.
  Deferred reads never hold the write lock, so a long read such as the export does not block writers.
- **Every statement that one response's parts depend on runs in one `Read`.**
  One deferred read transaction sees one snapshot, so a list and its total, or the totals, groups, recurring hashes and series of the stats, never disagree about a row written meanwhile.
  Applies to `Count` beside `List`, and to `core.List` and `core.Stats`.
- **`busyWrites` counts `SQLITE_BUSY` at `BEGIN`, inside the transaction and at commit alike.**
  `BEGIN IMMEDIATE` takes the write lock, so writer saturation shows up at `BEGIN` as often as inside the transaction function.
- **SQLite errors are classified by result code through `errors.As` on the driver's `*sqlite.Error`, masked to the low byte.**
  Extended codes such as `SQLITE_BUSY_SNAPSHOT` share the low byte with their primary code.
  `IsBusyCode` never reads the message, so a path or other text quoted in an error cannot make it true.
  `IsBusy` falls back to the message only for errors produced outside the driver or whose chain was flattened to a string.
- **`Open` retries its first connection while it fails with `SQLITE_BUSY`, starting no attempt after `busyTimeout`.**
  Switching a fresh file to WAL can fail with `SQLITE_BUSY` without consulting the busy handler when another process opens the same file at the same moment.
  Applies in `pingWhileBusy`.

## Opening and migrating

- **The `application_id` stamp (`"afb1"`), not the schema version, tells this schema from the previous major version's.**
  The previous major version also numbered its init migration 1, so its version alone would pass the too-new check.
- **The stamp is written before `schema_version` exists, and only on a file with no schema object at all.**
  An open interrupted after the stamp still passes the next time, and that open completes the migration.
  Tables, views, indexes and triggers all count: any object means the file belongs to something else.
  The stamp is spliced into the `PRAGMA` text because `PRAGMA` takes no bound parameter; the value is a package constant, never input.
- **`bootstrap` creates the stamp and the `schema_version` row inside one `IMMEDIATE` transaction.**
  Two processes opening the same fresh file at once (`serve` and a restore) serialise on the write lock, so both come up and `schema_version` holds exactly one row.
- **A database that already carries the stamp and a `schema_version` row is read on the reader pool, without the write lock.**
  Opening it beside a busy writer (a backup or an import next to `serve`) then does not wait on that writer.
- **`applyMigration` re-reads the version under the write lock before applying anything.**
  Another opener, possibly a newer binary, may have migrated the file since `bootstrap` read it.
  An already-applied migration is a no-op, never "table already exists", and a version above the binary's is refused with `ErrSchemaTooNew`.

## Schema shape

- **The two friction projections (`category`, `fix_status`) and the context `origin` are `VIRTUAL` generated columns.**
  The payload and the context stay the single source of truth, so a redaction's tombstone has no `category`.

## Grouping and buckets

- **A stats group never contains a row whose grouping key is `NULL`.**
  The predicate is also what lets SQLite use the partial indexes on `category`, `fix_status` and `origin`, which are only usable under it.
  Applies in `StatsGroups`.
- **`GroupKeys` names only real columns, so the store never interpolates input into the grouping SQL.**
- **A stats bucket is computed from whole seconds, floored also before 1970.**
  `date()` rounds a fractional `unixepoch` to milliseconds, which carries `23:59:59.999999` over midnight and pushes year 9999 out of range.
  A week bucket is the ISO Monday on or before the day: step back six days, then forward to the next Monday or stay on one.

## Marking

- **The row count `MarkProcessed` returns includes re-marks with identical values.**
  Whether a row changed is decided by the caller from `ProcessingStates`, read before the mark.

## Query plans

- **`TestQueryPlans` pins how the bundled SQLite plans each query, on an empty table and without `ANALYZE`, which is how a fresh deployment runs them.**
  Where an index exists for the access path, the plan must use it by its whole name (`ix_submissions_kind` must not pass for `ix_submissions_kind_created`) and must not scan the main table.
  Where none exists, the scan is recorded so a change in either direction is a visible decision.
  Known scans and sorts: a `kind` list reads the `(kind, created_at)` index and then sorts by id, because that index orders by `created_at`; there is no `created_at` index; `model`, `harness` and `schema_version` groups build a temporary b-tree; the series walks the filtered rows; `q` alone walks the table.
  `TestSessionQueryPlans` requires every session-state lookup and update to go through a primary key, never a scan.
- **The session-state statements (`sqlGetSession`, `sqlListSessions`, `sqlMarkSession` and the others in `sessions.go`) are package-level constants.**
  `TestSessionQueryPlans` explains those constants, so the plan it pins is the plan of the SQL the code runs.

## Database URI

- **`FileURI` percent-escapes the path, so `?`, `#` and `%` stay part of it.**
  SQLite decodes `%XX` in a URI path, and the driver splits the query at the first raw `?`.
- **A Windows path with a drive letter gets a leading slash in the URI.**
  Without it the colon reads as a URI scheme; SQLite's Windows VFS drops the slash again.
- **A path beginning with `//` is written after an empty authority (`file:////x`).**
  SQLite then reads the path verbatim instead of taking its first segment for a host; on Windows `//` names a UNC share.

## Capture policy and pushes

- **`CapturePolicy.Enabled` is the last successfully observed consent, not permission to upload: `State` must also be enabled.**
- **The selected organisation of a server is stored apart from each organisation's `checked_at`.**
  `checked_at` ordering alone cannot represent switching back, at the same timestamp, to an organisation with its own stored consent epoch.
- **`SetCapturePolicy` clears the previous selection and writes its replacement inside one `DB.Write`.**
  Both roll back together when writing the replacement fails a schema constraint.
- **`NextCaptureGeneration` is called inside `DB.Write`, and that transaction is never held open over the network.**
  `CaptureGenerationCurrent` checks ordering inside the same transaction that selects the cache or commits a discovered observation.
- **`SuspendCapturePolicy` is a compare-and-set against the exact consent the upload used.**
  A stale response cannot suspend a newer request or credential.
- **`MarkCaptureNotice` is a compare-and-set on the notice version actually printed.**
  A concurrent refresh to a different notice cannot be marked by a stale caller.
- **`KeepSessionManifest` keeps the first manifest written for an upload identity.**
  Concurrent attempts then use the same manifest.
