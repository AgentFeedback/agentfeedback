# Session stores

`agentfeedback sessions status` prints the session stores of this machine.
This doc covers where each coding-agent harness keeps its session logs, and what the reader of each takes as a prompt, a result and a span, and what it skips.
Read it when a session is missing or misread, or before you change a session reader; the commands and formats are in [sessions.md](sessions.md).

| Section | Read when |
|---|---|
| [Stores and readers](#stores-and-readers) | You need the store path, the reader or the working-directory check of any harness, or how a session is named |
| [Claude Code](#claude-code) | You read or change how Claude Code sessions are read: spans, prompts, results, what is skipped |
| [Oh My Pi (omp)](#oh-my-pi-omp) | The same for omp, its session root and its capture |
| [Pi](#pi) | The same for pi, its session root and its capture |
| [Codex](#codex) | The same for Codex rollouts, and how their metadata is checked against the policy |
| [Copilot CLI](#copilot-cli) | The same for Copilot CLI events |
| [Gemini CLI](#gemini-cli) | The same for Gemini CLI chats |
| [OpenCode](#opencode) | The same for OpenCode V1, and how its database is opened |
| [OpenCode 2](#opencode-2) | The same for OpenCode 2 |
| [Cursor](#cursor) | You need what the hooks index, what is captured, and why Cursor has no digest |
| [Antigravity](#antigravity) | You need why Antigravity and Devin sessions are not read |

## Stores and readers

| Harness | Reader | Store (moved by) | Working directory, checked before the session is opened |
|---|---|---|---|
| `claude-code` | `claude-code-jsonl` | `<config dir>/projects/<encoded launch directory>/<session id>.jsonl` (`$CLAUDE_CONFIG_DIR`, else `~/.claude`) | the encoded project directory name, before; each entry's `cwd`, after |
| `codex` | `codex-rollout` | `<codex home>/sessions/YYYY/MM/DD/rollout-*.jsonl` and `<codex home>/archived_sessions/rollout-*.jsonl` (`$CODEX_HOME`, else `~/.codex`) | the `session_meta` first line, read alone, before; `turn_context`, after |
| `copilot` | `copilot-events` | `<copilot home>/session-state/<session id>/events.jsonl` (`$COPILOT_HOME`, else `~/.copilot`) | `workspace.yaml` beside the log, before; `session.start` and `session.context_changed`, after |
| `gemini-cli` | `gemini-cli-jsonl` | `<gemini dir>/tmp/<project>/chats/session-*.jsonl` (`$GEMINI_CLI_HOME/.gemini`, else `~/.gemini`) | `<project>/.project_root`, before; the metadata line's `directories`, which the log records only for sub-agents and `/dir add`, after |
| `omp` | `omp-jsonl` | `<agent dir>/sessions/<project>/*.jsonl` (hook-recorded root, else Linux `$XDG_DATA_HOME/omp`, else `~/.omp/agent`) | the bounded session header's `cwd` and `additionalDirectories`, read alone before the body |
| `pi` | `pi-jsonl` | `<agent dir>/sessions/<project>/*.jsonl` (hook-recorded root, else `~/.pi/agent`) | the bounded version-3 session header's `cwd`, read alone before the body |
| `opencode-v1` | `opencode-sqlite` | `$OPENCODE_DB` (a relative one under `<data home>/opencode`), else `opencode.db` and `opencode-*.db` in `<data home>/opencode` (`$XDG_DATA_HOME`, else `~/.local/share`) | the session row's `directory`, before; each assistant message's `path.cwd`, after |
| `opencode-v2` | `opencode-v2-sqlite` | the same databases, read only when they have a `session_v2` table | the session row's `directory`, before |

OpenCode V1 session references use `opencode-v1:<id>`.
The input alias `opencode:<id>` resolves and marks the same session.
Local session state recorded under the alias is kept under the canonical name with its processed progress; saved harness selections accept the alias too.
The alias changes no store path, SQLite reader format, detector version or finding idempotency key: retrying a span filed under it uses its original key.

OpenCode 2 (checked with 2.2.6) stores sessions in a different schema in the same database files, and migrates a V1 database in place: it adds its own rows with the same session ids and keeps V1's tables.
A database with a `session_v2` table is therefore read only by `opencode-v2`; the V1 reader skips it, so a session is never listed under both names.
Sessions migrated this way are listed once, as `opencode-v2`, and their V1 state does not carry over: they read as new, so a scan files their findings again under new keys and `sessions push` uploads them again under `opencode-v2`.

A directory variable that is not an absolute path is ignored.
A store directory that cannot be listed, or a session file whose directory entry cannot be read, is named in the store's `problems` and its sessions are not listed; a watermark row whose file it hides is `unreadable`, not `absent`.
A recorded working directory that is not an absolute path is ignored, as if not recorded.
Every reader takes a result's status from the harness's own record where there is one and otherwise from fixed texts of the harness, matched literally, so a reworded denial or abort message in a new harness release is missed: Claude Code and OpenCode read it as a plain error; Codex as ok unless an exit code says otherwise; Gemini CLI as an error, or as interrupted on a cancelled call;
Copilot CLI takes denials and aborts from records, not texts.

A session is named by its ref, `<harness>:<session id>`; an event of a digest adds `#<span>`, the reader's id of the log entry that carries it (per reader below).

## Claude Code

- Span: the entry's `uuid`; a tool call's span is that of the assistant entry carrying its `tool_use`.
- Prompt: a `user` entry with text that is not `isMeta` and carries no `tool_result`; one starting `[Request interrupted by user` is an interrupt.
- Results: `is_error` makes a result fail; it is denied when it contains `The user doesn't want to proceed with this tool use` or `has been denied`, interrupted when `toolUseResult.interrupted` is true or it contains `[Request interrupted by user`.
  The log records no exit code: the digest reads it from an `Exit code N` first line.
- Not read: subdirectories of a project directory, sub-agent transcripts among them.
  The encoding turns every byte outside `[A-Za-z0-9]` into `-`.

## Oh My Pi (omp)

`omp:<header id>` identifies the harness, independently of its model/provider: Codex running inside omp is still `omp`, not `codex`.
Discovery reads the header, not the filename, for identity.
The reader supports version-1 through version-3 JSONL journals, including a leading fixed-width title slot.
Missing versions use omp's legacy version-1 interpretation.
Its format evidence is the [upstream source at `f2ee6ba9`](https://github.com/can1357/oh-my-pi/tree/f2ee6ba9b3e00b379c7c12b9d99ef6369fd08f3f/packages/coding-agent/src/session); verification uses synthetic fixtures, not private transcripts.

The default store is `~/.omp/agent/sessions`; on Linux, an absolute `XDG_DATA_HOME` selects `$XDG_DATA_HOME/omp/sessions`.
Each native hook records its own absolute `PI_CODING_AGENT_DIR` session root for later discovery.
The shared variable alone does not assign a custom directory to both harnesses.
Without a hook record, only the harness's conventional agent directory is accepted.
Discovery does not follow custom-session breadcrumbs or descend into child transcript directories.
Subagent journals are not independent sessions in the local inventory.

- Prompts require explicit `attribution: "user"` and must not be synthetic.
  For user-attributed `skill-prompt` invocations, only the authored prompt from skill details is counted, not the expanded skill instructions.
  Other custom notices, injected instructions, continuation messages, agent-attributed messages and un-attributed legacy messages are not counted.
  Zero prompts can mean missing attribution, not an absence of human work.
- The reader includes retained journal branches, not only the active model context.
  Parent links and active-leaf markers do not filter historical work.
  Compaction and branch summaries are not new prompts; removed history cannot be recovered.
  Entry ids provide `--context-from` spans; legacy entries without ids use byte offsets, which can change when the journal is rewritten.
- Tool calls and results are paired by call id and journal ancestry.
  A replay on another retained branch is a separate execution, attributed to its result entry; a duplicate result on the same branch is refused.
  Failures and interruptions use structured harness records and recognized harness-generated interruption messages.
  A missing result is not evidence of success.
- Complete journal revisions are fingerprinted: rewrites, including same-size edits, invalidate processed progress.
  A changed revision is digested in full rather than treating it as an append-only tail.
  Stable span-based filing keys still deduplicate repeated findings.
- Collection policy and repository vetoes apply before reading the body; header metadata is revalidated when the body is opened.
  Symlinks and nonregular sources are refused.
  Digests retain the shared bounds and scrubbing, and local status/marking use the shared session database.

Native `omp-jsonl` capture is available through `sessions push` and the automatic sweep under the same consent and collection rules as other supported formats.
Session attribution is not proof of which instructions were historically installed; a study requiring that provenance must establish it separately.

## Pi

`pi:<header id>` identifies pi independently of omp and its model/provider.
The `pi-jsonl` reader discovers version-3 journals under `~/.pi/agent/sessions/<project>/*.jsonl` by default.
Its hook records its own absolute `PI_CODING_AGENT_DIR`, or `PI_CODING_AGENT_SESSION_DIR` when supplied; omp's hook record never overrides pi's root.
Identity and collection gating come from the bounded session header.
Symlinks and nonregular sources are refused, and header metadata is revalidated before the body is read.
Parent-session paths are not followed.
Support is covered by synthetic native-schema fixtures, not a live pi session.

- User-role messages count as prompts; pi does not require omp's attribution field.
  Thinking blocks, custom records and compaction records are not prompts.
- Retained branches are read, not only the active context.
  Entry ids are spans; entries without ids use byte offsets.
  Rewrites invalidate digest progress through the complete-line fingerprint.
- Assistant `toolCall` blocks pair with `toolResult` messages by call id and ancestry.
  Sibling-branch results count separately; duplicate results on one branch and missing or duplicate call ids are refused.
  `isError` marks a tool error; an assistant's `stopReason: "aborted"` marks interruption. omp-specific result-detail flags are not interpreted as pi interruptions.
- Native `pi-jsonl` capture uses the same persisted ordered revisions, scrubbing, repository vetoes and server consent checks described in [Push](sessions.md#push).

## Codex

- Span: the call's `call_id`; a prompt from an `item_completed` `UserMessage` item, its item `id`; any other entry `L<offset>`, its line's byte offset.
  A rewritten rollout changes `L` spans.
- Prompt: `event_msg` `user_message` and `item_completed` `UserMessage`, never `response_item` user messages, which also carry injected context.
- Results: the first output line of a call is its result.
  A legacy result (`function_call_output` text) is classified from the text Codex writes, never the command's output: the header lines before the first line that is exactly `Output:`.
  An exit code of 0 there is ok.
  Otherwise `exec command rejected by user`, `patch rejected by user`, `rejected by configuration` or `automatic approval review denied the action` in the header is denied (without an `Output:` line, only when the text starts with it), a line starting `aborted by user` interrupted, and a non-zero exit code in a `Process exited with code N` or `Exit code: N` header an error.
  The oldest form (`{"output", "metadata"}`) is classified by its `metadata.exit_code` alone.
  A later `item_completed` (`failed`, `declined`), `patch_apply_end` or `mcp_tool_call_end` refines the status, and the exit code when it records one; one that changes the status moves the call's result to its line, so an incremental digest reports it.
  A `turn_aborted` with reason `interrupted` interrupts every call still without a result.
- Metadata: the `session_meta` first line is read alone, one byte at a time, nothing past its newline, at most 1 MiB.
  When it is longer, is not `session_meta` or does not decode, and the policy has `deny_paths` or `opt_in_only`, the session is `denied` without being read ("the session metadata could not be read, so the policy could not be checked"); without such a policy it is read and checked by its recorded working directories.
  The read checks its first line again: a `cwd` other than the one the gate checked makes the session `unreadable` ("the session changed since its policy was checked").
- Not read: a compressed rollout (`.jsonl.zst`, listed `unsupported-format`), and the `history_base` prefix of a paginated rollout, kept in another file.
  The session id is the file name after `rollout-<time>-`, without the extension; a session id in both `sessions` and `archived_sessions` is listed from `sessions`, the other named in `problems`.

## Copilot CLI

- Span: the event `id`; a tool call's span is that of its `tool.execution_start`.
- Prompt: `user.message` with source `user` (or none) that is not an autopilot continuation.
- Results: the first `tool.execution_complete` of a call: error code `rejected` or `denied` is denied; success with no exit code or exit code 0 is ok; anything else, success with a non-zero exit code included, is an error.
  The exit code is `shellExecution.exitCode`, else, for a shell call (tool `bash` or `powershell`, a start with `shellToolInfo`, or a complete with `shellExecution`), the closing `completed with exit code N` line.
  `permission.completed` with a `denied-` kind denies a call without a result, with `cancelled` interrupts it; one after the result changes nothing.
  `abort` interrupts every call without a result.
- Not read: events with an `agentId` (sub-agents), the `session-store.db` index and the legacy flat transcripts.
  Only a top-level `cwd:` scalar (or the JSON member `cwd`) of `workspace.yaml` is read, and only from a regular file of at most 64 KiB.

## Gemini CLI

- Span: the message `id`.
  A message written again under its id updates its entry in place: a rewrite of an already-digested message updates its text or model without reporting it again.
  A call's result is the first line that records it in a terminal status.
- Prompt: a `user` message with text, not only function responses, not starting with `<session_context>`, and not a slash command (a first word matching `/[A-Za-z][A-Za-z0-9_-]*`, so `/home/u/x fix this` is a prompt).
- Results: status `error` is an error, `cancelled` interrupted; `[Operation Cancelled] Reason: User denied execution.` or `Tool execution denied by policy.` is denied.
  Gemini CLI records no exit code: a `run_shell_command` result whose trailer (the final lines starting `Error: `, `Exit Code: `, `Signal: `, `Background PIDs: ` or `Process Group PGID: `) has an `Exit Code: N` line (N not 0) is an error with that exit code, one with a `Signal:` line an error without; lines the command printed are not read.
- Working directory: `.project_root` is read only from a regular file of at most 4 KiB, and not at all when collection is disabled.
- Not read: `chats/<parent session id>/` subdirectories (sub-agents), and `session-*.json` single-document sessions of releases before v0.39.0, listed `unsupported-format`.
  A `$patch` record is not applied, and messages a `$rewindTo` removes are kept: they happened.

## OpenCode

- Span: the message id of a prompt, the part id of a tool call.
- Prompt: a user message's text parts that are neither synthetic nor ignored; a user message counts once it has a part.
- Results: a `completed` tool part is ok unless `metadata.exit` is a non-zero integer (an error with that exit code), or null with the shell tool's abort note (interrupted) or timeout note (an error).
  An `error` part is interrupted when aborted, denied when the user or a rule refused it or a question was dismissed, else an error.
  A `metadata.exit` of 1.0 is exit code 1.
  An assistant message ended by `MessageAbortedError` is an interrupt.
- Not read: child sessions (`parent_id` set: sub-agents).
  A session is laid out as a virtual append-only log, one record per message then per part, so offsets, sizes and watermarks work as for a file.
  A record holds only the fields that are final once the row is complete, so OpenCode's later rewrites (a user message's summary, a tool part's compaction time) do not change it.
  A user message without parts, an assistant message not completed, or a tool part not finished, ends it like a final line without its newline, and the session's mtime is its `time_updated`.
  A session id in two databases is listed from the first, the other named in `problems`.
  A session whose `directory` changed since it was listed is `unreadable`.
- Open: never written, and never opened `mode=ro` (SQLite opens and creates the `-shm` file read-write even then): always `immutable=1`, so no lock is taken and no `-wal` or `-shm` file is opened or created.
  The database file and its `-wal` are checked (existence, size, mtime) before and after the read; a change discards the read and reads once more, and a second change makes it `unreadable` ("the database changed during the read").
  Rows still only in OpenCode's write-ahead log are not seen until OpenCode checkpoints them into the database file, at the latest when it exits; the session then reads as `appended`.

## OpenCode 2

- Store: tables `session_v2`, `session_message` (one row per message, typed `user`, `assistant`, `system`, `idle` and others, ordered by `seq`) and `session_part` when present; opened, checked and retried as for V1.
- Span: the message id of a prompt, `<message id>/<index>` of a tool call embedded in an assistant message, `<message id>/<ordinal>` of a part row.
- Prompt: a `user` message with non-empty text.
- Results: a tool is `completed` (ok, unless `state.metadata.exit` is a non-zero integer: an error with that exit code) or `error` (an error; the 2.2.6 samples show no abort or denial text to classify).
  An `idle` row with outcome `interrupted` is an interrupt.
- Layout: a virtual append-only log, one record per message then per part, each holding only fields final once complete; an assistant message without `time.completed`, or with a streaming or running tool, ends it.
  A file a tool returned is recorded without its inline `data:` content (its type, name and MIME type stay).
  A session moved to another directory (`location-switched`) records both directories, and both are checked against the `[collect]` rules.
- Not read: child sessions (`parent_id` set).

## Cursor

Hook-indexed listing and capture are supported; semantic digests are not.
`postToolUseFailure`, `stop` and `sessionEnd` record the conversation id, absolute transcript path beneath the home directory, workspace roots and reported cwd in the existing owner-only session counters cache (seven-day retention).
`install cursor` wires all three events; `sessionEnd` is fire-and-forget.
No transcript is opened by the hook.

Listing and push apply collection policy and repository upload vetoes to every recorded workspace root and the reported cwd before opening the transcript.
The first root supplies the displayed project.
Missing or invalid roots are `unknown-project`; symlinks (including ancestor components) and nonregular files are refused.
A symlinked home or ancestor therefore prevents capture.
Only complete lines are captured, labelled `cursor-agent-transcript` for both IDE and CLI sessions.
Transcript mtime supplies the capture timestamps; tool counts and model metadata are unavailable.
Automatic mixed-harness digests skip Cursor without opening its transcripts.
After seven days without a hook update, cache pruning removes the transcript pointer; the transcript remains untouched but is no longer discoverable until another hook indexes it.

Verification is documentation-based, using the official [hooks contract](https://cursor.com/docs/hooks) and [CLI changelog](https://cursor.com/docs/cli/changelog), checked 2026-11-10, plus synthetic IDE and CLI fixtures.
No installed Cursor version was live-verified.
The CLI changelog's Claude Code-compatible JSONL claim does not establish digest compatibility; both surfaces remain storage-only.
The IDE format lacks tool results, timestamps, call ids and cwd.
The undocumented SQLite/protobuf stores (`store.db`, `state.vscdb`) are not read.

## Antigravity

Not read.
`transcript.jsonl` under `<app data dir>/brain/<conversation id>/.system_generated/logs/` records steps with a status but no working directory or call ids; its directory differs per product surface, it is rewritten on compaction, and versions before agy 1.2.4 omit failed steps.
`conversations/*.pb` are encrypted and the `*.db` files undocumented.

Devin: no documented local session store; not read (best effort).
