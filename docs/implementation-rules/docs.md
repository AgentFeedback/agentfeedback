# Implementation rules: docs

The rules the code of the `docs` package keeps that the code does not show, each with its reason.
Read the section you need before you change `docs/embed.go`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Package role

- **The `docs` package exists only because `go:embed` cannot reach a parent directory, and only `internal/api` uses it.**
  It embeds `docs/openapi.yaml` verbatim, so a binary carries exactly that file; `internal/api` resolves its schema references and serves the bundled document as JSON at `/api/v1/openapi.json`.
