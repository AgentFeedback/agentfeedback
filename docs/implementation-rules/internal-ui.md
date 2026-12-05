# Implementation rules: internal/ui

The rules the code of `internal/ui` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/ui`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Request checks

- **`ServeHTTP` checks the Host, then the Origin, then the token, then the method, and only then routes the path.**
  A request refused before the token is verified is answered by `plain`, whose short text body carries nothing of the token.
- **`strip` compares the launch token in constant time.**

## Record warnings

- **`recomputeWarnings` leaves an inferred kind (`unknown`) out of the rebuilt envelope.**
  The decoder then infers the kind again, as it did at create, so the recomputed warnings match what create produced.

## Links and templates

- **`queueView.Next` and `queueView.First` hold `url.Values.Encode` output, already query-escaped.**
  The template only normalises them and must not escape them a second time.

## Static script

- **Every page works without `app.js`.**
  The script only rewrites each `time` element into the browser's local time.

## Tests

- **`sessions_test.go` produces a store failure by putting a file where the archive directory belongs, never by permission bits.**
  The tests may run as root, which ignores permission bits.
- **The `sessionsSource` fake fails any API access even when the page ignores the source's error.**
  Session status always stays local, and the fake makes an accidental API read visible.
