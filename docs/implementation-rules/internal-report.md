# Implementation rules: internal/report

The rules the code of `internal/report` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/report`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Letter thresholds

- **`Grade` rounds the score to four decimals before it compares it with the letter thresholds.**
  A weighted float sum can land just below `0.9` when the exact score is `0.9`.
  Rounding first keeps such a score an A, whatever the float sum came to.

## Page assets and the CSP hash

- **`mustAsset` normalises every embedded asset to LF line ends before the page inlines it and the CSP hashes it.**
  A browser hashes an inline element's text after HTML parsing has turned CR LF and lone CR into LF.
  A CR left in by a CRLF checkout would make the hash differ, and the CSP would refuse the asset.

## Report schema and decoding

- **`Count` decodes any integral JSON number, `3.0` and `1e1` included.**
  JSON Schema takes any integral number as an integer, so the schema accepts those spellings and only refuses a fraction.
  The Go decoder runs after the schema and must accept every spelling the schema accepted.
- **`Check` asks the validator to assert `format` for `generated_at`.**
  JSON Schema 2020-12 treats `format` as an annotation unless the validator is told to assert it, so a malformed date-time would otherwise pass.
- **The schema's label enums and the grade's label tables are one list.**
  For each rubric in `Rubrics`, the `label` enum in `schemas/checkup-report.v1.json` lists exactly its labels in order, then `insufficient_evidence`; `TestSchemaLabelsMatchRubrics` enforces it.

## Share card script

- **`card.js` cuts a word that overflows the card on code points, never inside a surrogate pair.**
