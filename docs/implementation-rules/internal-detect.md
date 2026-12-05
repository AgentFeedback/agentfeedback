# Implementation rules: internal/detect

The rules the code of `internal/detect` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/detect`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Locking

- **The counter lock is best effort: `tryLock` reports false only when another process holds the lock, and a file system or platform that cannot lock goes on without one.**
  The per-session counters only decide whether to show a note.
  The automatic sweep lock in `internal/capture` is the opposite and fails closed.
  `lock_unix.go`, `lock_other.go`.
- **Once the deadline has passed, whether before the lock is taken, after `fn` or just before the write, `Update` releases the lock and returns `ErrLocked` without writing.**
  `ErrLocked` then always means nothing was written.

## Payload fields

- **`Parse` reduces a failure's tool name with `SafeTool` (characters outside `[A-Za-z0-9._:/-]` replaced, at most 64 bytes) and its error class to the fixed set in `errorClasses`, any other class being `error`.**
  Both come from the harness payload and are stored in the session file and shown in the note.
- **A Cursor payload whose `cwd` is present but not a non-empty string clears the transcript path.**
  Malformed optional metadata must clear an older hook mapping rather than leave it in place.
  `parse.go`.

## Session files

- **`StatePath` keeps `opencode-v1` counters under the `opencode` directory.**
  Deployed V1 hooks keep their session files and the sibling file locks.

## Note text

- **A pending note keeps the facts of the crossing that made it pending, and the end of the turn drops it.**
  A later failure in the same turn changes the counters but not the note a deliver event gives.
  `Decide`.
- **`Text` drops control and Unicode format (category `Cf`) characters from the session id and shell-quotes it when it holds anything outside `[A-Za-z0-9._-]`.**
  The note puts the id into a command the agent runs.
- **When the note would reach `MaxText` bytes, `Text` leaves out the command excerpt first and only then the `session_id` context.**
