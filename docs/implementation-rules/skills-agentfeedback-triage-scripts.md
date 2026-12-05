# Implementation rules: skills/agentfeedback-triage/scripts

The rules the code of `skills/agentfeedback-triage/scripts/` keeps that the code does not show, each with its reason.
Read the section you need before you change the triage helper `cluster.py`; a comment in that code that holds only this file's path and an anchor cites a section here.

## cluster.py

- **`MAX_STATE_TOKENS` (30000) and `MAX_REQUEST_TOKENS` (60000) sit below Jev's budgets of 32k tokens for state plus the longest question and 64k for state plus all questions.**
  Size is estimated at 2.5 bytes per token, with headroom.
- **`evidence` is the only report text sent: the summary from the row, every other field from its payload.**
- **A choice's probabilities may miss a sum of one by half a cent per option.**
  Jev rounds each option to two decimals independently.
- **The API key travels to `curl` through a config on stdin, never argv, with `--disable`, no redirects, no retries and no endpoint override; `--max-time` bounds the whole HTTP transaction.**
- **Question ids are not sent to the model, so each question names its two reports by index and id (`compare_chunk`).**
- **Below a batch size of 4, and for a chunk over budget, `cluster.py` sends one request per pair; a pair over budget alone is marked unassessed without a request.**
  Chunks hold an even number of reports, built from blocks of `size // 2`.
- **When every answer of a batched request is unassessed, `cluster.py` stops sending.**
  That is a failed request, not one bad answer; it does not hammer an unavailable service, and the untouched pairs remain manual.
