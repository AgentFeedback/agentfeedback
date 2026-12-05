# Implementation rules: internal/mcp

The rules the code of `internal/mcp` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/mcp`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Argument decoding

- **Tool argument errors use the detail codes and `?name` pointers of the REST query grammar, and tool argument sets are named and spelled as the REST query parameters.**
  A tool argument error then reads like the matching query parameter error.
  `args.go`.
- **`readArgs` checks argument names in sorted order.**
  The reported error is then deterministic when several arguments are wrong.
- **Under a `/mcp/{project}` preset, `withPreset` refuses a create body that already has a top-level `project`, and passes a body that is not an object through unchanged.**
  Core rejects a non-object body with its own error, so the tool does not pre-empt it.

## Raw bytes and number spellings

- **`submit_feedback` hands core the argument bytes as sent, and `respond` answers raw bytes as they are; `withPreset` inserts only the `project` member and leaves every other byte untouched.**
  Number spellings reach `content_hash` through a tool exactly as they do through REST, and the structured content keeps them on the wire.
  The relay (`call` in `relay.go`) uses the text block's bytes as structured content when the remote sent its body as both, so number spellings pass through it too.
- **Tests compare a tool's structured content after decoding, not byte for byte.**
  The SDK client decodes structured content into `float64` numbers.
  `call` in `helpers_test.go`.

## Transports and registration

- **`register` is the one registration point of both transports: a tool added there is served over Streamable HTTP and stdio alike.**
  Only the session tools and the `[local]` arguments `context_from` and `ordinal` of `submit_feedback` are conditional, on `Config.Sessions` and `Config.ContextFrom`.
- **Only the stdio transport sets `Config.ContextFrom`; the HTTP transport never takes `context_from` or `ordinal`.**
  They name an entry of a session log on the machine the server runs on.
  `contextfrom.go`.
- **The HTTP layer that mounts `Handler` owns authentication, the body limit and the error shape of transport failures, not this package.**
  The same server is built for stdio, which has no HTTP layer.
  The transport's plain-text errors are rewritten into the Error shape there; its JSON-RPC errors pass through with the status the transport sets.
- **A transport without the HTTP middleware sets `Config.CallContext` to attach a request id to every `tools/call`.**
  A tool error carries the Error shape with a request id on every transport.
- **`New` builds an unscoped and a preset server once at construction, and panics when either fails.**
  A tool schema or instructions that cannot be built then fail at startup, not on a request.
- **`maxServers` bounds the per-connection server cache, and a request-derived base URL over the length limit is not embedded in the instructions (the placeholder is rendered).**
  The base URL can come from the `Host` header, so both the cache key set and the instructions text are client input.
- **`Preset` normalises a `/mcp/{project}` path segment by running the write path on a body carrying only that member, not with a separate normaliser.**
  A preset then normalises exactly as the envelope's `project` member does.

## Tool annotations and schemas

- **`annotations` sets every hint explicitly; no tool is destructive and every tool has `OpenWorldHint` false.**
  No tool reaches outside the service.
- **The input schema of `submit_feedback` states a JSON type for each envelope member (`envelopeTypes`), but the write path accepts and coerces any type.**
  The schema is guidance to the model, not the validation the service applies.

## Relay

- **`CallTimeout` is one minute.**
  The slowest shared tools are a `list_submissions` page with `include=payload` and a `stats` over a large table, whose answers can run to tens of MiB.
  A minute leaves them room on a slow link and still ends a call to a server that stopped answering.
- **The relay gives the SDK `DiscardLogger`, and every message built from a remote error passes `RelayConfig.Redact`.**
  SDK diagnostics and remote errors can quote what a remote sent, and nothing reaches stderr unredacted.
- **`NewRelay` does not serve a remote tool named like a session tool.**
  The session tools are answered on this machine.
- **A tool the SDK refuses to register is an error from `NewRelay`, never a panic.**
- **`reconnect` replaces the remote session only when no other call already did.**
  Concurrent calls that all saw the same gone session reconnect once, not once each.

## Tests

- **`fakeRemote` finishes recording a session before a test can drop or count it.**
  The HTTP response can reach `Connect` before the handler records the session.
  `relay_test.go`.
