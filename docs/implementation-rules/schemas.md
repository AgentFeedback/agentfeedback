# Implementation rules: schemas

The rules the code of the `schemas` package keeps that the code does not show, each with its reason.
Read the section you need before you change `schemas/embed.go`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Package role

- **The `schemas` package exists only because `go:embed` cannot reach a parent directory.**
  Code that needs the envelope or kind schemas imports `pkg/schema`, which compiles them, never `schemas` directly.
  `internal/report` compiles `checkup-report.v1.json` from it, which is not a submission schema.
