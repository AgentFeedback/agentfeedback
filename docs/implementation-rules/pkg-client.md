# Implementation rules: pkg/client

The rules the code of `pkg/client` keeps that the code does not show, each with its reason.
Read the section you need before you change `pkg/client`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Raw bytes and stdout

- **`pkg/client` passes submission bodies and server responses through as raw bytes and never decodes them into `map[string]any` to re-encode them.**
  A spool or `rejected/` entry splices `Body` and `Response` into its wrapper as given (`encode`), because `json.Marshal` would compact them and escape HTML characters.
  `PrepareBody` changes no byte of the body other than the `key` value it inserts or replaces.
- **Nothing in `pkg/client` writes to stdout; the caller prints the `Outcome` line last with `Write`.**
  The final stdout line of a submitting command is always the machine-readable result.
  Notes meant for a person go to stderr.

## PrepareBody mirrors the server's decoder

- **`PrepareBody` reads `kind` and `key` the way the server's decoder does: member names match exactly (case-sensitive) and the last top-level occurrence wins.**
  The client compares the server's echo against these values exactly, so a different reading would spool every accepted answer as `malformed_response`.
  `kind` is `schema.Token` of the last `kind` string, or `unknown` when it is absent, not a string or blank, as the server infers it; `key` is `schema.Trim` of the last `key` string.
  An absent `key` gets a generated UUID spliced after the opening brace; a last `key` that is `null` or blank has that value alone replaced; any other type is an error.

## Retry table

- **`send` classifies every answer by one retry table that `Submit` and `Flush` share:**
  a transport error (dial, reset, timeout) spools with backoff (`network` or `timeout`);
  `408`, `429`, `500`, `502`, `503`, `504` and any other 5xx spool with backoff (`server_<code>` or `rate_limited`);
  `401` spools without backoff (`unauthorized`); a 3xx or `404` spools without backoff (`wrong_url`);
  `409` is kept nowhere (`mismatch`); any other 4xx goes to `rejected/` (`rejected`);
  a `200` or `201` naming a positive id, exactly the expected kind and exactly the expected key is delivered;
  any other 2xx, an unreadable body, a body over 48 MiB, or an unknown status spools with backoff (`malformed_response`).
- **A hold (`401`, 3xx, `404`) means a setting is wrong (the key or the URL): the entry stays in the spool with no backoff and a flush pass stops there.**
  Nothing else can be delivered until the setting is fixed.
- **Backoff is 30 s doubled per send and capped at 1 h; a server's `Retry-After` wins when longer and is itself capped at 24 h.**
  Only the exponential part is capped at `backoffCap`, so a long `Retry-After` is honoured past the hour.
  A negative or unreadable `Retry-After` counts as zero.
- **The notes for a person (warnings, a refused key, a wrong URL, a refusal) are written to stderr inside `send`.**
  `Submit` and `Flush` then say the same thing for the same answer.
- **Redirects are never followed, by `Client` or `OnboardingClient`; `New` copies a caller's `http.Client` and never changes the caller's.**
  A 3xx is an `*APIError` carrying `Location`, which the retry table treats as a wrong URL.

## Streaming

- **`Stream` has no overall timeout but cancels the request when no byte arrives for 60 s (`streamIdle`), failing the read with a `*TransportError` that names the stall.**
  The dial limit still applies.

## Local destination

- **A spool entry bound to `LocalDestination` is due again at once, with no backoff.**
  The next local-mode command's start-up pass is the retry, so nothing hammers the database.
  `nextAttempt` gives a hold the same no-backoff treatment.
- **Over the local database a flush pass stops at the first entry the database cannot take.**
  Every later entry would wait out the same busy timeout.

## Spool ownership and binding

- **`pkg/client` owns only `af1-` files in `spool/` and `rejected/`; every other name there (the bash client's `friction-*.json`, `*.rejected` and `.tmp.*`) is left alone.**
  `pruneTemps` removes only this package's `.tmp-` temporary files older than 24 h, never the bash client's `.tmp.` files.
- **`rejected/` sits beside `spool/`, not inside it, and is never read for sending; a flush only prunes it.**
- **A spool entry without a destination is an error and is quarantined, never sent.**
  There is no way to know which server it was meant for.
- **`HasDue`, which reads no configuration, does not count an entry past retention as due; `HasDueFor` does, for a known destination.**
  Only a flush bound to an entry's destination may expire it, so counting expired entries in `HasDue` would keep an entry bound elsewhere due forever.
- **Spool files are written atomically: a fresh `0600` temporary file `.tmp-<name>.<random>` in the same directory, fsync, close, rename, and the temporary file removed on any failure (`writeAtomic`).**

## Concurrent flushes

- **`flushOne` claims an entry, then re-reads the claimed file and re-checks that it is still due and bound to this client's destination before sending.**
  Another process may have rescheduled it since the listing, so a claim is read again rather than trusted.
- **An in-flight claim older than a minute is stale and the entry is retried; a claimed entry whose answer cannot be filed stays in `spool/` rather than being deleted.**
  A flush may run where nobody reads stderr, so deleting it would lose the payload; it is sent again once the claim is stale and ages out under the spool's retention.
- **An unreadable `af1-` spool file is moved to `rejected/` unchanged, never retried, and recorded as an error line in the client log (`quarantine`).**
  A pass whose stderr nobody reads still leaves a record.
  A quarantined file has no readable `rejected_at`, so `pruneRejected` ages it by mtime.

## Client log

- **The client log line never holds the payload, a message body, the URL or the API key.**
  Of the body's context it keeps only `session_id`, and only when it is a string of at most 128 bytes.
- **A failure to write the client log is one stderr warning and never changes the outcome.**
- **`rotateIfFull` renames `client.jsonl` to `client.jsonl.1` only while the path still names the file the writer holds.**
  A process that lost the race to another rotation reopens without renaming, so it never overwrites the other process's `.1`.
- **`MarkFiled` ignores its own failure.**
  The filed marker only quiets a hook's note.

## Inbox delivery

- **`Deliver` sends once and keeps nothing: no spool entry, no `rejected/` file, no client log line and no stderr note.**
  The caller owns the body and decides where it goes after the answer.
  `Problem` is cut at 64 KiB, as in a `rejected/` entry.

## Onboarding

- **`OnboardingClient` sends no installation API key and uses no cookies, redirects, retries, spooling or client logging; a supplied `http.Client` is copied with its cookie jar disabled.**
- **`OnboardingError` never discloses the server's messages, bodies or request ids; `Code` is set only for recognised device-token errors.**
- **`DeviceToken` polls once and never sleeps or retries; the caller owns polling and waits at least `Interval` between requests.**
- **Keys and polling codes from the server must be single printable-ASCII tokens (`safeOnboardingToken`).**
  Any other value could inject headers, terminal controls or whitespace into a config file.
- **`Capabilities` reads only the operations the server advertises, never guessing from a server name or following OpenAPI references; email login requires both device POST operations.**
