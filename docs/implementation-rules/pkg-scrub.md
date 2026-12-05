# Implementation rules: pkg/scrub

The rules the code of `pkg/scrub` keeps that the code does not show, each with its reason.
Read the section you need before you change `pkg/scrub`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Idempotence

- **A value that is exactly a marker or exactly an upper-case variable reference (`$NAME`, `${NAME}`) is left alone.**
  Scrubbing scrubbed text then changes nothing.
- **Markers contain `[` and `:`, and no token rule may match either.**
  A marker is then never matched again; a new rule must keep that true.

## Token-level JSON scrubbing

- **`JSON` rewrites only string values and keeps member order, duplicate members and number spellings, writes strings without HTML escaping, and returns the input itself when nothing matched.**
  `INGEST_SCRUB` runs it before decoding, so the decoder must see the body as sent apart from the replaced strings.
- **`Tree` changes values only inside a map or slice; on a bare string it returns zero counts.**
  A Go string cannot be changed in place; scrub a bare string with `String`.

## Test fixtures

- **Test fixtures are built from repeated characters.**
  No real credential, and nothing a secret scanner would take for one, may appear in the source.
