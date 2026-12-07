# Implementation rules: internal/capture

The rules the code of `internal/capture` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/capture`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Discovery and error text

- **`discover` sends the authenticated policy request first.**
  Public discovery that lacks a route must never hide a key that cannot read the policy (401/403).
- **No capture error carries server or reader bytes: not the response body, `Location`, request id or server error message, and not JSON decoder errors; errors are fixed sentinels with at most the HTTP status.**
  Servers and proxies can include credentials in those, and a JSON syntax error can quote bytes of an untrusted response.
  `discovery.go` (`decodeObject`), `push.go`, `Refresh`.
- **`decodeObject` rejects non-objects, trailing values and duplicate member names.**
- **`decodePolicy` parses `OrgID` with `uuid.Parse` only after `validPolicy` accepted it, and ignores that parse's error.**
  `validPolicy` accepts only the canonical 36-character UUID form, so the parse cannot fail there.
  `discovery.go`.
- **`Status` strips terminal controls and known credential formats from the server-provided organisation name.**
- **A push result's public JSON carries only scrubbed metadata and fixed outcome reasons, never private policy scope material.**
  `PushResult`, `push_edges_test.go`.

The failed sweep log groups final per-session errors by reason code and records only the codes and counts in alphabetical order.

## Consent and policy generations

- **A refresh that learned no authenticated identity keeps the latest organisation's consent epoch, even when another caller refreshed it meanwhile.**
  `policy.go`.
- **An older policy response never grants permission once a newer refresh has allocated its generation, even before the newer one has an observation.**
  `boundary_test.go`.
- **`Push` refreshes consent before enumerating or opening any session, and `authorized` checks the same generation immediately before every network stage; it never upgrades a cached observation to new consent.**
- **Even display (`scopedPushRows`) never crosses a credential or organisation switch that happened after its caller selected the policy.**
- **`CachedPolicy` is for offline display only and is never permission to upload.**
  `Push` refreshes.

## Envelope and parts

- **The source identity (`key`) and `harness` are set after metadata scrubbing.**
  They must survive scrubbing unchanged.
  `envelope.go`.
- **`splitTranscript` bounds each part by both its raw UTF-8 bytes and its canonical serialized request bytes, preferring a complete line and splitting a single oversized line at codepoint boundaries.**
  It counts JSON escapes instead of serializing, so partition selection does not allocate repeated multi-megabyte JSON strings.
- **The line boundaries `scrubTranscript` holds back mirror `scrub.String`'s only cross-line rules: private-key bodies and incomplete bearer or assignment prefixes.**
  A change to the cross-line rules of `scrub.String` needs the same change here.
  `transcript.go`.
- **Only the latest outcome of a session controls `too_large` and rotation suppression.**
  `push.go`.

## Upload protocol

- **`installation` uses `key.prefix` from `GET /api/v1/meta` when present and otherwise the short hostname, also when meta answers 401, 403, 404 or 405; it never derives a prefix from the plaintext API key.**
  The hosted meta response has no prefix today; `key.prefix` is its documented optional extension.
- **An upload sends parts only against the manifest this attempt reconstructed.**
  A concurrent attempt may have stored a manifest with different mutable metadata.
- The completion receipt carries a positive JSON integer in `submission.id`; checking the raw digits preserves precision.
  The begin receipt requires `submission_id`, with a decimal string for a completed upload and `null` otherwise.
- **The complete request has no request entity: not `{}`, not `null`, no JSON framing.**
  `upload.go`.

## Automatic sweep

- **`CachedSweepPolicy` never creates or migrates a database, changes a policy or contacts the server, and opens SQLite with a zero busy timeout.**
  It runs in a hook, which must never wait for the normal writer timeout; the caller supplies a short context deadline.
- **`CachedSweepPolicy` treats an intact schema older than migration 004 (no capture tables) as a no-op, but a current schema missing its capture tables as an error.**
  Capture tables first appear in migration 004.
- **The sweep lock fails closed: on Unix a lock failure other than "held elsewhere" is an error, and on a platform without supported locking the sweep is a successful no-op.**
  The sweep lock guards uploads, unlike the advisory counter locks of `internal/detect`.
  `sweep_unix.go`, `sweep_other.go`.
- **`Sweep` releases its lock by `Close`, never `LOCK_UN`.**
  The child inherits the same lock ownership, and an explicit unlock would also unlock the child's open file description.
- **`Sweep` persists `push.last-started` before `cmd.Start`.**
  A fast child must not finish before its start marker exists.
- **The child resolves the same cache and data directories as its parent.**
  `AcceptSweep` checks ownership against them.
- **`AcceptSweep` accepts a handoff only when the inherited handle names the stable lock inode, carries its random ownership token and still holds the platform lock; anything else fails closed rather than run an unprotected upload.**
  The control environment marker alone is not sufficient.
- **`AcceptSweep` unsets the control environment variable before `Push` runs.**
  No subprocess of `Push` may receive the control marker.
- **The detached worker arms its deadline watchdog from the launcher's lock metadata before waiting or opening the session store.**
  The pass context expires at the launch deadline, and the independent watchdog fires 15 seconds later if normal cancellation has not finished.
  It uses completed passes’ recorded outcomes and counts an interrupted pass once as deferred, even when a synchronous read or scrub prevents identifying a session.
  The timer and the normal finish share the lock guard so only the owner writes the summary.
  Before taking that guard, the watchdog arms an independent three-second exit timer so a stalled summary or log write cannot retain the process.
  A reserved revision is reused for the same fingerprint, and the persisted manifest lets a retry discover acknowledged parts or a completed upload after an interruption.
- **A `SweepRun` stays open for the whole `Push` call, including policy refresh and outcome recording.**
  It owns the inherited lock until `Finish` or `Close`.
- **`Finish` writes the run summary by owner-only atomic rename before releasing ownership, and releases the lock even when the write fails; `ReadLastRun` reads only a complete summary, never partial progress.**
- **On Windows, sweep ownership is the open lock file's write-sharing denial, so the lock file is never deleted or replaced.**
  Windows byte-range locks are not inherited by the child, while the write-sharing denial stays effective until both the parent and the inherited child handles close.
  `sweep_windows.go`.
- **On Windows, `acceptSweepLock` proves ownership with an unchanged-size truncate, not by opening a readable handle.**
  `FILE_SHARE_READ` lets ordinary readers open the inode, but no second open can obtain write access while the inherited write-sharing denial is alive.
- **Recovery after a crashed sweep relies only on the kernel releasing the lock, retried with nonblocking attempts: never PID guessing or lock-file deletion.**
  `sweep_test.go`.

## Tests

- **Scrubbing tests check the actual serialized upload content, not only a helper's output.**
  Serialized JSONL must never bypass decoded-string scrubbing on the consumer path.
  `transcript_test.go`.

## Push status

- **`PushStatus` describes currently eligible source revisions, not digest state, and its `Skipped` counts only sources suppressed as `too_large`, never policy refusals.**
  `PushSummary` leaves a `refused` candidate out of every count.
- **`PushedRevisions` reads only the push rows of exactly the policy's destination, installation and consent scope (`scopedPushRows`) and never opens a source.**
  `sessions list` shows the pushed revision from it.
- **`PushSummary` reads source metadata under the same gates as the digest, so a source refused by filesystem policy is never read, and returns zero counts for a policy that is not enabled.**
  A policy that is not enabled gives no current upload eligibility.
