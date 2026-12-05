# Implementation rules: pkg/envelope

The rules the code of `pkg/envelope` keeps that the code does not show, each with its reason.
Read the section you need before you change `pkg/envelope`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Rules read from the schema

- **The decoder reads its byte limits, trim and token rules, truncation policy, context limits and recommended list from the compiled envelope schema at package init, and panics when the schema lacks a member or rule it depends on.**
  A missing rule is a programming error; the decoder never runs a silently weaker decode.
  `BodyLimit`, `MaxDepth`, the `schema_version` spelling rule and `schemaVersionMax` are stated only in the contract's prose, so they are Go constants, and the tests pin each one to the contract files (`conformance/manifest.json` for `MaxDepth`, the envelope schema's maximum for `schemaVersionMax`).

## Body limit and memory

- **The HTTP layer reads a body through a limiter of `BodyLimit+1` bytes before calling `Decode`.**
  `Decode` takes the whole body as bytes, so it can only reject an oversize body after the caller read it; the limiter is what makes the limit bound memory.

## Import re-decodes stored envelopes

- **The import path re-decodes stored envelopes with `DecodeWithLimits`, never with `Decode`, because a stored envelope can exceed both request limits.**
  Invalid UTF-8 expands to U+FFFD, so a stored envelope can be larger in bytes than the body that produced it.
  Inference nests values deeper than the body, up to `StoredDepthHeadroom` levels.
- **`StoredDepthHeadroom` is 2 because `payload.moved` is the only nested destination of inference and no rule places a value below `payload.moved.<name>` or `payload.moved.value`.**
  A top-level member (container level 2) moved under `payload.moved.<name>` lands at level 4, which is the deepest case.
  Context values, `occurred_at_raw`, coerced members and `payload.context_overflow` hold only strings, so they move no container.
  An inference row that places a value deeper must raise `StoredDepthHeadroom`.
- **A stored envelope is a fixed point of the write path: decoded again as import does (kind left out when inferred), it stores the same bytes.**
  This is why a member trimmed in step 1 is trimmed again after a cut, in the decoder and in `pkg/schema`'s guide alike.
  `FuzzDecode` asserts it.

## Warnings budget

- **The warnings of one decode are bounded by count and by the bytes of code plus pointer.**
  A body nested deep under long member names makes every pointer repeat every name above it, so without a bound the warnings can outweigh the body by orders of magnitude.
- **Moving, dropping or collapsing warnings is a subtree operation on the `details` trie, never a scan of every warning.**
  A body with a warning per member must decode in time linear in its size; `decode_test.go` checks it.

## Parsing

- **The parser repairs invalid UTF-8 in the raw bytes first and resolves escapes on the repaired text second.**
  As a consequence a backslash before a non-ASCII byte is an invalid escape, a syntax error.

## Payload sharing

- **`Envelope.Payload` is shared, not copied, with the trees `Tree` and `IdentityTree` return.**
  The decoder never touches the result after `Decode` returns; a caller that mutates the payload changes every view of it and owns the consequences.

## Test design

- **`TestDecodeDifferential` sends bodies to the Python reference in one batch, base64-encoded.**
  One batch keeps interpreter startup out of each case.
  Base64 preserves malformed UTF-8 and duplicate object keys, which a JSON string would not carry.
- **`FuzzDecode` uses `encoding/json`'s grammar check as the oracle for "is JSON".**
  It keeps number spellings out of the question (`1e400` is valid JSON), which is what makes it usable as an oracle; a token scan decides "is an object" and the nesting depth.
