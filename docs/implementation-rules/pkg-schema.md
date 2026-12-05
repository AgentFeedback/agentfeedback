# Implementation rules: pkg/schema

The rules the code of `pkg/schema` keeps that the code does not show, each with its reason.
Read the section you need before you change `pkg/schema`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Explicit kinds only

- **The decoder never calls `Validate` for an inferred kind (`unknown`, with `missing_kind`).**
  The answer would be a spurious `no_schema`.

## Strictness at init

- **Every shipped schema compiles against an allow-list of keywords and value shapes identical to the reference implementation's, and any other keyword fails at package init.**
  No keyword is ever silently ignored.
  Metaschema validity of the files is the contract gate's job (CI), not this package's.
- **A schema file with a member name repeated in one object fails to compile.**
  `encoding/json` keeps the last value silently; a schema file must not rely on that.
  Applies in `firstDuplicateKey`.
- **A compiled `Schema` node is immutable after init: every accessor, and `Document`, returns a copy or another immutable node.**

## Guide behaviour

- **The guide walker descends only where the schema has a subschema.**
  Its recursion is bounded by the schema, never by the payload.
- **The guide matches the reference implementation in two edge cases: an `items` schema without any keyword is skipped, and `enum` is not applied to arrays or objects.**
  The reference treats an empty dict as false; no shipped schema declares `enum` on an array or object.
  Applies in `apply` in `guide.go`.

## Numbers

- **Numbers are compared as exact decimals of their spelling, with the exponent kept as decimal digits, never converted to a machine integer or float.**
  A spelling of any length then compares exactly and costs only its own length.
  Applies to `decimal` and `bigInt` in `number.go`.

## Stored envelopes stay a fixed point

- **The guide trims a `trim` string member again after `TruncateBytes` cuts it, unless the member is token-normalised.**
  A stored envelope decoded again must store the same bytes, so the guide keeps the same trim-after-cut as the decoder ([pkg-envelope.md](pkg-envelope.md#import-re-decodes-stored-envelopes)).
  Applies in `apply` in `guide.go`.
