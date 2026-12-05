# Implementation rules: internal/localmode

The rules the code of `internal/localmode` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/localmode`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Routes and key

- **The local target mounts no `/mcp`, metrics, health or readiness route.**
  Nothing listens and nothing scrapes in local mode; `MCPServer` builds the stdio MCP server over the same service instead.
- **`Key` is a fixed constant and guards nothing.**
  The request never crosses a process boundary, so the key never leaves the process.

## Database file modes

- **`Open` creates the database file empty with mode `0600` before SQLite first opens it.**
  SQLite treats an empty file as a new database, so the mode is set at creation rather than after it, and the file never exists with a looser mode.
  The `-wal` and `-shm` files SQLite creates take the database file's mode.
- **`Open` tightens the database and its `-wal` and `-shm` files once more after the open.**
  A creation that was interrupted can have left one of them looser.
- **A failed `chmod` in `Open` is a warning, not an error: the open proceeds.**
  `doctor` reports what is left with the `chmod` to run.

## In-process transport

- **`Transport` returns the response as soon as the handler's status is known and streams the body through a pipe.**
  A streamed export is read as it is written instead of being buffered whole.
- **The reader side of the pipe follows the request's context.**
  A cancelled or timed-out request fails the body with the context's error, which also fails the handler's next write, so neither side waits on the other.
  A read after the context ended reports the context's error, as a network body would.
- **`responseWriter` snapshots the headers at `WriteHeader`; later changes to them are ignored.**
  `net/http` ignores them too, and the local transport behaves as the HTTP transport does.
