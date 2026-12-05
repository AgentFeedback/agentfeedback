# Implementation rules: internal/api

The rules the code of `internal/api` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/api`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Authentication

- **API keys are compared as SHA-256 digests in constant time.**
  Neither the key's content nor its length leaks through timing.
- **An empty configured key authorises nothing.**
  Callers of `keyEqual` reject an empty configured key before calling it.

## Routing and route errors

- **An unknown path in a key-protected route space answers 401 without the key and 404 with it.**
  An unauthenticated caller then cannot map the route space.
  `/api/v1` is always key-protected; `/mcp` only when it is mounted.
- **A public route answers a wrong method with 405 without requiring a key.**
- **A path `ServeMux` would redirect (not in cleaned form, or bare `/api/v1`) answers 404, never a redirect; in a key-protected space the key is checked first.**
- **Unmatched routes answer in the API's Error shape, never `ServeMux`'s plain text.**
  `jsonRouteErrors` runs the handler `ServeMux` returned for a no-match against a discarding writer to tell 404 from 405 and obtain its `Allow` header, without re-deriving the route table.
- **Any method but `POST` on `/api/v1/submissions/processed` answers 405.**
  Otherwise the `/api/v1/submissions/{id}` routes would take `processed` as an id.
- **Every response carries `Cache-Control: no-store` except a 2xx of a public route or an operational endpoint; their errors still carry it.**
- **A route whose contract lists no 400 ignores its query string.**
  Applies to the handlers in `handlers.go` and `mcp.go` that say so, and to create.

## Query grammar

- **The raw query is decoded pair by pair, split on `&` with `;` rejected.**
  A malformed percent-encoding then names its parameter: `?<name>` for an undecodable value, `?` with the raw name for an undecodable name.
- **Query parameter names are checked in sorted order.**
  The reported error is then deterministic.

## Bodies and streaming

- **`readBody` reads at most `limit+1` bytes.**
  Core can then answer 413 for an over-limit body without the transport reading it all.
- **The export sends its headers and 200 only on its first write.**
  A `Problem` core returns before writing (all validation failures) still becomes a JSON error.
- **An export error after the first write ends the stream without its trailer, never with an error body.**
  A missing trailer is how a reader tells a truncated export.
- **`HEAD /api/v1/export` stops at the export's first write.**
  HEAD only needs to know that the parameters pass core's validation.

## MCP

- **Plain-text errors of the MCP transport (status 400 or above, not `application/json`) are held back and answered in the Error shape; its JSON-RPC errors pass through unchanged.**
  MCP clients parse JSON-RPC errors themselves, and those carry no `request_id`.
  A held error is never flushed.
- **A request-derived base URL longer than `maxDerivedBase`, or a `Host` that does not normalise, renders the placeholder instead.**
  Client input then cannot grow the server's cache or the instructions without bound.

## Middleware, logging and metrics

- **`recoverPanic` sits innermost and re-panics `http.ErrAbortHandler`.**
  `observe` then sees and records the 500 it writes and the access log line is still emitted; `http.ErrAbortHandler` is the deliberate abort the server handles itself.
- **A caller's `X-Request-Id` is echoed only when it is 1 to 128 bytes of `[A-Za-z0-9._-]`; otherwise a fresh id is generated.**
  An echoed id lets a client retry be correlated with the server's log lines.
- **The access log leaves out the operational endpoints.**
  They are polled every few seconds and would bury everything else.
- **`submissions_created_total` records every 200 as `existing`.**
  Core does not tell a keyed replay from a keyless duplicate on 200.
  A 409 is `mismatch`, any other 4xx `rejected`; a server error is not an outcome of the submission.
- **A request `ServeMux` does not match is labelled with the outer pattern `/api/v1/` under `/api/v1/`, and `unmatched` elsewhere.**
  A scanner then cannot create unbounded metric series.
- **The database state metrics are read at scrape time.**
  The numbers are then never a stale cache.

## Bundled OpenAPI document

- **`openAPIDoc` keeps the YAML's key order and resolves every reference into `../schemas/` inside the one document.**
  The envelope schema becomes `components.schemas.Envelope`, keeping a fragment ref's fragment under it; each kind schema is inlined as the component that referenced it (`FrictionPayload`, `ReviewPayload`), and refs to it elsewhere point there.
- **A mapping that refs a kind schema file beside other keys is a bundling error.**
  Bundling it would rewrite the ref into a reference to the component itself.
- **A ref outside the shipped schema files is a bundling error.**

## Operational endpoints

- **`/ready` answers 503 `unavailable` in the Error body while shutting down and whenever the database does not answer or its schema is not the one this binary writes.**
  A wedged database then fails the probe instead of reporting `READY` while every write fails.
  Applies in `handleReady`.
