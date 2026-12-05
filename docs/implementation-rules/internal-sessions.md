# Implementation rules: internal/sessions

The rules the code of `internal/sessions` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/sessions`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Package boundary

- **Package `sessions` sends nothing anywhere: it reads harness files and the local database only.**
  The package doc states this as the package's contract.
  Uploading a transcript is `sessions push`'s job, outside this package, so reading or capturing a log never sends it.

## Format baselines

- **The Codex reader follows the rollout format of openai/codex `rust-v0.161.0`, and the Copilot reader the session-events schema bundled with `@github/copilot` `1.0.92`.**
  These are the upstream versions each reader's format rules were taken from.

## Capture

- **`CaptureCandidate.Cwd` and `CaptureCandidate.Cwds` are unscrubbed filesystem paths, not scrubbed transport metadata.**
  Policy and repository checks need the real paths; scrubbing them would break `[collect]` and `[sessions] push = false` enforcement.
- **A refused `CaptureCandidate` carries no transcript metadata.**
  A session the policy refuses exposes nothing read from its source.
- **Rechecks use the source's own recorded paths (`captureSource.cwds`), never the public `CaptureCandidate.Cwds`.**
  Public metadata is not the authority for the source's recorded paths: a caller may change or clear it, and the repository policy must still apply.
- **`captureEvaluate` checks every recorded cwd before exposing any bytes, and rechecks the previously known paths before reopening a selected source.**
  It uses the digest's gate and metadata validation first, so capture never admits what a digest would refuse.
- **`CaptureCandidates` and `CheckCapture` never write `sessions_seen` and never retain raw transcript bytes.**
  A capture candidate is a complete session revision independent of digest watermarks, so capturing a session leaves its digest state unchanged.
  `CaptureCandidates` with no refs lists only supported capture sources; a named unsupported or missing session stays an explicit outcome.
- **A caller of `OpenCapture` reads the stream to EOF and closes it successfully before sending anything.**
  Both EOF and close recheck the source and reject one that changed while the caller consumed its bytes (`ErrCaptureChanged`).
- **`captureContextReader` checks cancellation on every `Read`.**
  A parser that buffers ahead would otherwise keep reading after the context is cancelled.
- **`TestCaptureOpenCodeCancelsCandidateAndMessageReads` must not run in parallel with other reader tests.**
  Its hooks replace package-level seams that every reader uses.

## Cursor transcripts

- **The name of a Cursor index file must be the `detect.StatePath` of the original conversation id, not of its sanitised spelling.**
  The filename binds the index to the conversation it names; `readCursorIndex` refuses an index whose recorded id does not map back to its own path.
- **Lexical containment under home never authorises a Cursor transcript on its own: `cursorPathInfo` also refuses a symlink in every component, home and its ancestors included.**
  A path that is lexically beneath home can still resolve elsewhere through a symlinked component.
- **`cursorReader.open`, which also reopens a source for raw capture, resolves the transcript through an `os.Root` at home and validates the opened descriptor before reading any byte.**
  The root confines resolution even while an ancestor is being replaced.
  Descriptor identity and the repeated no-symlink checks reject a file replaced between the check and the open.
- **`openCursorFile` opens with `O_NONBLOCK` on unix.**
  A checked regular file may be replaced by a FIFO before the open; a blocking open would then wait for a FIFO writer before the descriptor could be validated and refused.

## Claude Code slash commands

- **A user text counts as a slash command only when it starts with a command tag, either `<command-name>` or `<command-message>`.**
  Claude Code writes `<command-message>` before or after `<command-name>` depending on the release, so both orders must match.
  A command named mid-sentence is not a command.
  A command counts as a skill use only when the skill inventory holds a skill of that name (`addCommandSkill`).

## Codex rollouts

- **After a revert, Codex names a rollout `rollout-<local time>-<thread id>_<rollout id>.jsonl`; the session id is still the whole name after the time, without the extension.**
  `codexSessionID` must accept both name forms.
- **`codexFirstLineCap` is large because Codex's session metadata first line may carry long base instructions.**
  A first line over the cap is refused as unreadable metadata under a `deny_paths` or `opt_in_only` policy, so the cap must exceed real metadata lines.

## Copilot listing

- **Copilot `candidates` reads each session's `workspace.yaml` while listing, but never opens `events.jsonl`.**
  `workspace.yaml` is store metadata, not session content, so reading it before the policy is applied does not read the session.

## Environment and opening

- **The package reads no environment variable itself: everything it takes from the caller's environment comes in `Env`.**
  The caller resolves `$CLAUDE_CONFIG_DIR`, `$CODEX_HOME`, `$GEMINI_CLI_HOME`, `$XDG_DATA_HOME`, `$OPENCODE_DB` and the cache root before calling.
  An unset or relative `Env.CacheDir` disables the hook-indexed readers.
- **A session file that is a FIFO or a device is never opened with a blocking open.**
  Opening a FIFO waits for a writer and a device can read without end, so `readSkillFrontMatter` opens only a regular file, and the omp reader uses the shared nonblocking opener so a FIFO raced in after validation cannot hang the read.
- **The omp reader validates every ancestor directory and the opened descriptor before it reads a byte.**
  `os.Root` confines path resolution while an ancestor is being replaced; validation of directories does not follow symlinks in their ancestors (`omp.go` `open`).

## Formats followed

- **Each reader follows a named upstream format version; a change of reader behaviour is checked against that source.**
  Gemini CLI: google-gemini/gemini-cli v0.63.0, `packages/core/src/services/chatRecordingService.ts` and `chatRecordingTypes.ts`.
  OpenCode V1: OpenCode 1.18.35, tables `session`, `message` and `part`.
  OpenCode 2: OpenCode 2.2.6 for the session tables, 2.2.7 for the instruction tables.
  omp: oh-my-pi `session-entries.ts` and `ai/types.ts`.

## Gemini CLI

- **A `$set` record that carries `messages` is read as those messages written again at its line.**
  It is a control record of Gemini CLI's format, not an entry; read as rewrites, its messages keep the place of their first write.
- **A cancelled `run_shell_command` call keeps its cancelled status whatever its trailer says.**
  Only an ok or error call is turned into an error by a non-zero `Exit Code: N` or a `Signal:` line, because the shell tool records a command that exited non-zero as success.
- **The transcript text of a shell result loses its `<untrusted_context>` wrapper and its leading `Output: `.**
  The text then starts with the command's own output.

## oh-my-pi (omp)

- **The omp header is consumed through the metadata prefix reader, never as ordinary JSONL lines.**
  A pretty-printed header would otherwise be classified as malformed individual lines, and its title text could leak into prompts.
  The header reader buffers only the optional title and metadata, never the transcript after it, and accepts pretty-printed metadata within a fixed cap.
- **The omp reader follows no parent session, child transcript, blob or reasoning payload.**
  It reads the persisted journal, retained branches included, not the current model context.
- **An aborted omp assistant interrupts only calls named by an explicit call ID or carried by that same assistant.**
  Only those establish which retained branch's tools were interrupted; other open calls on sibling branches stay without a result.
- **A line assembled from `bufio.Reader.ReadSlice` fragments is copied before the next read.**
  `ReadSlice` reuses its buffer on the next fragment, so a fragment kept by reference is overwritten.

## OpenCode

- **The DSN path is percent-encoded with `store.FileURI`.**
  The `immutable=1` DSN is a `file:` URI, so the path is encoded as a URI path.
- **A function passed to `readOpenCode` must start afresh on every call.**
  A read during which the database or its `-wal` changed is discarded and run once more, so `fn` may run twice.
- **A streamed capture read (`readOpenCodeCapture`) is never retried: a source changed during it fails with `ErrCaptureChanged`.**
  A stream cannot retract bytes it already emitted, so a retry would append a second copy to them.
- **A database of the other OpenCode variant is skipped whatever its change stamp says.**
  A V2 database whose stamp changes on every read is still skipped by the V1 reader without a problem.
- **Message and part cursors share one read transaction, and ordered cursors carry row IDs only; prepared lookups fetch the current row's data in the same snapshot.**
  The database is opened with a single connection, so a nested part read cannot take another one.
  A cursor ordering whole rows would let SQLite buffer or spill transcript bodies in its sort, even without ordering indexes.
  Applies to `layout`, `layoutV2` and `loadCapture`.
- **An aborted V1 assistant message still inspects its later parts for an interrupted tool, even past the counted prefix.**
  Those parts suppress a duplicate message-level interrupt (`layoutMessage`).
- **OpenCode 2's instruction tables are checked before the read transaction starts.**
  The transaction takes the database's only connection.
- **OpenCode 2's location-switched rows are collected before the layout (`locationsV2`).**
  The `[collect]` policy then sees every previous and new directory even when the log is cut before a switch.
- **A V2 message that has `session_part` rows takes its items from them and ignores its embedded content.**
  Under `experimental.part_rows` OpenCode writes part rows instead of rewriting the message, so reading both would count a call twice.
  A row whose data is an object that does not decode as a message counts as complete with no content, as the V1 layout treats an undecodable row, so later rows are still read.

## Capture and metadata

- **Codex's capture model is the model of the last assistant activity; a later `turn_context` without an assistant entry does not change it.**
  The capture model enters upload metadata (`transcript.captureModel`).
- **In capture mode readers keep counts and status metadata, but no transcript text or tool body stays reachable through entries or call maps.**
  `captureOnly` discards record content after classification (`addEntry`); skill hits, instructions and skill listings are kept by neither.

## Listing

- **A session file whose mtime is before `Since` is skipped unopened.**
  The file's mtime bounds its last entry, so it cannot hold an entry at or after the cut (`evaluateAll`).

## Transcript arguments

- **A call's JSON input is scrubbed twice: value by value over the tree, then token by token over the compact JSON written without HTML escaping.**
  The token pass catches what the tree pass cannot see; `scrub.JSON` leaves object keys alone, and the string pass of `capped` scrubs them, since the compact JSON is written unescaped (`callArgs`).

## Tests

- **Tests that replace `opencodeStat` do not run in parallel.**
  The stat seam is a package-level variable.
