# Implementation rules: pkg/canonjson

The rules the code of `pkg/canonjson` keeps that the code does not show, each with its reason.
Read the section you need before you change `pkg/canonjson`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Never encoding/json

- **The canonical writer never uses `encoding/json`'s encoder.**
  It HTML-escapes and escapes U+2028 and U+2029, which canonical form forbids.

## Input contract

- **`Append` panics on any Go value outside the JSON tree, on a `json.Number` not spelled as a JSON number and on a string that is not valid UTF-8.**
  Each would make the output not JSON; the decoder never produces them, so the checks guard hand-built trees.
- **`AppendString` assumes valid UTF-8 and copies bytes through unchanged; a direct caller owns the validity check.**
  Non-ASCII text is never re-encoded; `Append` checks validity before calling it.
