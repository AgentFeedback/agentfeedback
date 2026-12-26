# Implementation rules: cmd/agentfeedback

The rules the code of `cmd/agentfeedback` keeps that the code does not show, each with its reason.
Read the section you need before you change `cmd/agentfeedback`; a comment in that code that holds only this file's path and an anchor cites a section here.

| Section | Read when |
|---|---|
| [Secrets in output](#secrets-in-output) | You change a message that can show a URL, a key or a key file |
| [Errors and exit codes](#errors-and-exit-codes) | You add or change a user-facing error |
| [Doctor](#doctor) | You change what `doctor` checks or reports |
| [doctor --init](#doctor---init) | You change how `doctor --init` checks its URL or places the config |
| [Config file](#config-file) | You change how the config is read, edited or locked |
| [Config menu](#config-menu) | You change the interactive settings menu |
| [Server configuration](#server-configuration) | You change what `serve` checks at start |
| [Session capture policy](#session-capture-policy) | You change the capture policy lookup, its cache or its notice |
| [digest](#digest) | You change `digest`: its output directory or its paging |
| [export](#export) | You change how an export stream is read |
| [Hook](#hook) | You change `hook`: its deadline, its state files or the Cursor mapping |
| [Tests](#tests) | You write or change a test of this package |
| [File inbox](#file-inbox) | You change inbox ingestion, its file moves, its lock or its cursor |
| [Start-up pass and local mode](#start-up-pass-and-local-mode) | You change the delivery pass before a command, or local mode |
| [init and server onboarding](#init-and-server-onboarding) | You change `init`, its prompts or an authentication source |
| [install](#install) | You change `install`: detection, step order, the manifest or the server choice |
| [issues](#issues) | You change the options or errors of `issues` |
| [MCP stdio server](#mcp-stdio-server) | You change `mcp` or its relay |
| [migrate](#migrate) | You change `migrate`: its target, chunks or paging |
| [Read commands](#read-commands) | You change `list` or another read command: filters, paging or output |
| [Processing commands](#processing-commands) | You change a mark body or `rekind` |
| [submit review](#submit-review) | You change `submit review`, its sweep or its marker |
| [serve and the router](#serve-and-the-router) | You change command dispatch or flag parsing |
| [report](#report) | You change `report render --open` |
| [Server setup files](#server-setup-files) | You change `serve --init` or `server install` |
| [Sessions commands](#sessions-commands) | You change `sessions list`, `sessions push` or the `sessions_list` tool |
| [Submit and flush](#submit-and-flush) | You change how a submission body is built or sent, or `flush` |
| [Schema skew](#schema-skew) | You change what happens on a database from a newer binary |
| [Skill renders](#skill-renders) | You change `skill render` |
| [UI](#ui) | You change the start, the shutdown or the shown server of `ui` |
| [Install manifest compatibility](#install-manifest-compatibility) | You change which manifests of other versions are accepted |
| [Test fixtures](#test-fixtures) | You change a fixture or golden of this package |
| [backup](#backup) | You change `backup` |

## Secrets in output

- **No error message, doctor line or outcome shows a credential: the API key, the content of an API key file, a `PUBLIC_URL` value or a URL's userinfo, query or fragment.**
  A user part alone can be a token, so the whole userinfo, user name included, is replaced by `REDACTED`.
  A URL that does not parse but holds an `@` is not shown at all, and a malformed URL is not echoed.
  A key file error names the path, never the content.
  A refusal of a URL that carries credentials must not print them, because the credentials are the reason for the refusal.
  `migrate` messages never name `AGENT_FEEDBACK_API_KEY` for the target key, which is read from stdin, and show neither key.
  Applies to `redactURL` and `keyCheck` in `doctor.go`, and to `shownURL`, `errAPIKeyFile`, `errPublicURL`, `errSkillServer`, `errMigrateBadTo` and `errInstallBadServer` in `errors.go`.
- **`binaryVersion` runs `agentfeedback version --json` of a hook's binary without the API key in the child's environment.**

## Errors and exit codes

- **Every user-facing error is a `userError`: what is wrong, then the next action, as one sentence; a usage error exits 2 and every other error exits 1.**
  A person or an agent reads the same shape from every command.
  `-h` passes through as `flag.ErrHelp`: it is a request, not a mistake.
- **Every user-facing error constructor gets an entry with sample arguments in the `catalogue` of `errors_test.go`.**
  The test checks only the messages the catalogue lists.
- **`serve --init` and `server install` refuse a path outside letters, digits and `/ . _ - + @ , =` (`errUnsafePath`).**
  The server files are written without escaping.

## Doctor

- **`doctor` names the `agentfeedback` on `PATH` as found, keeping a symlink, and counts a link and its target as one binary in either direction.**
  The hooks are wired to the symlink as well (Homebrew's `<prefix>/bin` link, not the Caskroom target), so doctor and the install warning show the same path install wires.
  Applies to `pathBinary`, `sameBinary` and `pathWarnings`.
- **A missing `agentfeedback` on `PATH`, or one that differs from the binary the hooks are wired to, is a warning.**
  The skill runs the `PATH` binary, the hooks run the wired one.
- **A config file that does not parse is a problem in the report, not the end of it.**
  `diagnose` resolves the mode over the file already loaded and goes on checking.
- **`doctor --init` always ends with its one JSON outcome line, even when the command line fails to parse.**
  `isInitArg` reads the raw arguments for that reason.
- **In local mode `doctor` reports a missing database without creating it, and a missing database is not a problem.**
  Opening an existing one checks its schema stamp.
- **`tailLog` reads at most the final 64 KiB of the client log; a line cut by that window is dropped, not counted as invalid, and a line holding the API key is dropped and counted as redacted.**

## doctor --init

- **`doctor --init` checks its URL with `checkBaseURL` only: an http or https URL with a host and no credentials, query or fragment.**
  The installer's shell and Markdown restrictions do not apply to a URL that only goes into the config file.
- **`placeFile` writes the config `0600` from creation through a temporary file in the same directory; without `--force` the file is linked into place, with `--force` renamed over the old one.**
  The link fails with `os.ErrExist` when the name exists, so without force an existing file is never touched.
  The temporary name never outlives the call.

## Config file

- **The client ignores config keys and tables it does not name, and `doctor` reports unknown keys only under `[collect]`, `[context]`, `[detect]` and `[sessions]`.**
  Ignoring them keeps a newer file readable by an older binary, which is why unknown top-level keys are left alone.
  Inside those tables a misspelt narrowing key would otherwise be silently not applied.
  Applies to `fileConfig`, `checkConfigKeys` and `unknownConfigKeys`.
- **An `AGENT_FEEDBACK_*` environment variable with an empty value counts as unset.**
- **Config lookups, edits and the unknown-key check match known keys case-insensitively, as go-toml v2 decodes them; an edit keeps the existing spelling of a key.**
  Matching any other way would introduce a second, competing spelling of a known key.
  Competing case variants are refused because the typed decoder's winner would depend on the encoder's ordering of map entries.
  Unknown keys keep their case-sensitive TOML meaning, including inside unknown tables.
  Applies to `configSettingsHas`, `configSettingsSpelling`, `checkConfigCase` and `unknownConfigKeys`.
- **A JSON array value for `collect.deny_paths` or `collect.opt_in_paths` is decoded element by element, and every element must be a JSON string.**
  Decoding into `[]string` directly turns a JSON `null` silently into an empty string.
- **Config writers lock `config.toml.lock`, a stable file beside the config, never `config.toml` itself.**
  The first atomic rename replaces `config.toml`, so a lock on it would stop serializing writers.

## Config menu

- **`runConfigMenu` shares one buffered reader with `install`.**
  An answer already buffered after a menu selection stays available to install's destination prompt; forwarding the original stdin would lose it.
- **A final unterminated answer is usable, but an empty EOF is not an empty answer.**
  An empty EOF must never clear a list or choose a harness.
  Applies to `readConfigMenuLine`.
- **The menu hands `install` and `uninstall` exactly one known harness name, never a flag, several targets or `all`.**
  `runConfigMenu` checks the name with `harness.Known` before it calls `runInstall` or `runUninstall`.
- **A single-target uninstall from the menu leaves every other installed harness, its manifest record and its files, untouched.**
  `configmenu_test.go` checks it against a harness installed independently.

## Server configuration

- **`loadConfig` fails at start on anything that would only surface later as a failed write, including a database directory that does not accept writes.**
  A misconfigured volume then fails at boot rather than on the first submission.
  Applies to `checkWritableDir`.

## Session capture policy

- **`capturePolicy` never uses the submission client or its start-up delivery pass, writes only the local policy cache and reads no session content.**
- **`sessions list` resolves the policy from the cache only (`cacheOnly`) and stays offline; every consent decision refreshes the policy instead.**
- **A capture notice is marked as printed only after the complete text output is written; a short write without an error counts as not delivered.**
  `writeCaptureOutput` is for human-readable output only; JSON callers must not use it.

## digest

- **`digest --out` takes a new or empty directory, never a symbolic link, and digest creates it `0700`; every file in it is created new, `0600`, never following or replacing an existing one.**
  Applies to `digestDir` and `createFile`.
- **A directory digest created itself is removed when no `digest.md` was written into it; a directory that existed before stays.**
- **When a page is too large (`client.ErrTooLarge`), digest halves the page size and asks for the same cursor again.**
  Payloads can be large.
- **A pulled row that is already processed makes digest exit 2 (`errDigestContaminated`).**
  The pull is then not the open queue it claims to be.

## export

- **`walkExport` holds at most one line beside the one being read, each capped at `exportLineMax`; a longer line is `errLineTooLong` with nothing more read into the buffer.**
  A record line is only known not to be the trailer once the line after it arrives.

## Hook

- **The detect part of the hook never writes the session file after the hook stopped waiting for it, and logs nothing more once the hook stopped waiting.**
  The file is last written `hookWriteMargin` before the detect deadline for that reason.
- **For `opencode-v1` the hook last-run and spawn-error files keep the name `opencode` (`hooks/opencode.json`, `hooks/opencode.spawn-error.json`).**
  The cache stays readable across the public harness rename, and V1 plugins already installed still write that physical path.
- **Every Cursor hook payload replaces the stored transcript mapping, clearing an old one when transcripts are disabled or the new path is unsafe.**
  Applies to `hookDetect` and `hookCursorSession`.
- **The hook treats a session as filed when a marker exists under either the raw session id or the id its note shows (`detect.CleanSessionID`).**

## Tests

- **Every test that runs the CLI isolates it: `isolate` clears every variable the client reads and points the config, cache and data directories at fresh temporary ones.**
  The real environment must never leak into a test, and local mode must never touch the real database.
- **`TestMain` stubs `pathBinary`, so no test finds an `agentfeedback` on the host's `PATH` unless it stubs `pathBinary` itself.**
- **With `runMainEnv` set to `1` the test binary runs as the `agentfeedback` binary.**
  The automatic sweep re-executes the running binary, and its children must dispatch the CLI, not recursively run the test suite.
- **Config-menu tests read their fixtures before `configMenuEnv` changes the working directory, and repository discovery in them must not read the checkout's own policy.**
- **A test that replaces a config file keeps the old inode open across replacements.**
  The filesystem could otherwise recycle it.
- **The Cursor hook fixture in `hookcmd_test.go` is a synthetic payload built from Cursor's official hook contract, not a live capture.**
- **A test that makes the local database read-only changes the mode of the `-wal` and `-shm` files too (`chmodAll`).**
  SQLite gives new sidecars the database file's mode, so a read-only database left alone would keep read-only sidecars after the file is restored.

## File inbox

- **`ingestInbox` drops a leading UTF-8 byte order mark before parsing a file.**
  Some Windows writers add one, and the file still holds one JSON object.
- **When a file's `context` is not an object and the writer already set `context_raw`, `inboxBody` keeps the writer's `context_raw` and leaves `context` as it is.**
  The server moves a non-object `context` into the payload itself, so the client does not overwrite the writer's own member.
- **A file is moved only while its name still holds the file that was read, compared by identity, size and modification time (`sameInboxFile`).**
  Identity alone is not enough: a file deleted and written again can get the same inode back (ext4 does), and a rewrite in place keeps it.
  Size and time still miss a same-size rewrite within one clock tick, which is why in-place mutation after publication is unsupported.
- **Inbox files are opened with `O_NONBLOCK` where the platform has it (`inboxOpenFlags`).**
  A FIFO swapped in after the `Lstat` check would otherwise block the open.
  `O_NOFOLLOW` is passed too, but an `os.Root` follows a link that stays inside it either way; the same-file check after the open is what refuses a swapped-in entry, also on platforms without `O_NONBLOCK`.
- **The `.reason` sidecar is created exclusively, so an existing entry of that name, a link included, is never written through; the file then lands in `rejected/` under another name.**
- **`fitName` keeps at most the last 255 bytes of a name, cut on a whole UTF-8 character, so the `.json` ending survives and a prefix (`<id>-`) or suffix (time, `.reason`) still fits.**
  255 bytes is the longest file name the common file systems take (`nameMax`).
- **`inboxHasCandidates` and `inboxHasEntries` count any error as "yes".**
  The pass then runs and reports the error instead of skipping it silently.
  A symlink alone counts for `inboxHasEntries`, so `ingest` still runs a pass that names it, but not for `inboxHasCandidates`, since no pass would deliver it.
- **`ingest` in local mode over a missing or empty inbox opens no database and creates none.**
  Invalid scheduler metadata is still surfaced when the last candidate has disappeared (`inboxSchedulerError`), but healthy metadata alone never turns an empty pass into a database write.
- **`lockInbox` locks the separate, stable `.cursor.lock` file, never the cursor file.**
  Cursor publication replaces `.cursor` by rename, which changes its inode.
  The lock covers the whole pass, so an older invocation cannot overwrite newer progress.
- **`writeInboxCursor` stores the cursor name as JSON bytes (base64), not as a JSON string.**
  File names need not be UTF-8 on Unix, and a JSON string would not round-trip them.

## Start-up pass and local mode

- **The start-up pass delivers due spool entries in best-effort order and never refuses the command's own write to keep the order.**
  When the pass fails and the database frees up a moment later, the command's write lands before the older entry, which the next pass delivers.
  Refusing the write would spool a report the database can take.
  Applies to `startupPass` in `mode.go`.
- **A local-mode command points the default logger at stderr for errors only (`openLocalClient`).**
  The in-process handler logs through the default logger; an access-log line per command would be noise, an internal error is not.
- **`--local` and `--server` are per-invocation overrides and are never written to any file (`modeFlags`).**
- **`localOpenSpoolReason` classifies a local open failure by the SQLite driver's result code, never by the error message.**
  The path or other text in a message can quote the busy wording, so text matching would misclassify.
- **`migrate --local` run in-process by `init` (`migrateLocalTo`) reads the local database and changes nothing in it: no spool delivery and no inbox ingest.**
- **`countLocalReports` opens the data-directory database read-only and never creates, migrates or writes it; a missing file counts 0.**
  Local reports never silently forward to a newly configured server, so a switch only names them.
  `doctorInitLocalReports` never copies them, and a failed count is a note, not a failure.

## init and server onboarding

- **`init` reads prompts from stdin only when stdin is a terminal and nothing else reads it.**
- **Onboarding checks that the config can be written, and refuses existing credentials, before it consumes a single-use source (an enrolment token) or asks the user to approve a device.**
  Unsupported methods are discovered before any local write.
  Applies to `onboarding.go` and `runInit`.
- **A pasted key keeps the refusal behaviour of a failed run, while a hosted key is saved before later prompts or wiring can fail.**
  A pasted key stays recoverable by the person; a hosted key is disclosed once.

## install

- **Harness detection is read before the run starts.**
  The run may create a harness's directory, which would otherwise make it count as detected.
  Applies to `wireHarnesses`.
- **Steps that run `claude` commands run before any file of another harness is written.**
  So `claude`'s own refusal comes before other files change, and the run's first manifest write is taken back.
- **When the server changes, the Claude Code MCP entry is removed and added again, not updated.**
  The entry names its server, and `claude` cannot update an entry in place.
- **The manifest is written before `claude mcp remove` runs and still names the entry's location.**
  An uninstall interrupted there is retried against the same `.claude.json`.
- **A manifest written by another version that names docs-skill files this binary does not have is still valid, and those files are removed.**
- **A manifest that is a symbolic link does not refuse a run that changes it.**
- **`install --server local` is refused when `AGENT_FEEDBACK_URL` names a server; install never records `local` beside a configured server.**
  Every command would still resolve the environment's server, so the record would name a server the commands ignore.
  Applies to `installServerNoPrompt` and `resolveInstallServer`.
- **`normaliseServer` passes every server but `cloud` through `skillgen.NormalizeServer`.**
  The URL is shown inside shell commands (next steps, manual steps) and must be safe there.
- **The manual steps' PowerShell skill command writes the skill file as UTF-8 without a byte order mark.**
  Manual steps resolve the server without a prompt and write nothing.
- **`install --check` never reports `current` when there is nothing left to check.**

## issues

- **Each scalar `issues` option refuses a second value (`issueOnceValue`) instead of the `flag` package's last-value-wins.**
- **`issueAPIError` prints the details of every error the server returns for an authorized request, conflict and version details included, not only a 400's.**

## MCP stdio server

- **`agentfeedback mcp` writes nothing but the protocol to stdout; every error and the in-process handler's log go to stderr.**
- **The relay's HTTP client has no overall timeout.**
  Each forwarded call has its own deadline (`mcp.CallTimeout`), the handshake and `tools/list` `relayConnectTimeout`.
- **A remote tool whose input schema is not an object or whose name is invalid is left out of the relayed tool list, with one warning on stderr naming it.**

## migrate

- **The `cloud` alias and `cloudURL` name `https://api.agentfeedback.dev`; the project has one domain, `agentfeedback.dev`, and the retired earlier domain is never a default.**
  A test pins the alias and the served contract's first server to that host, so an edit cannot point a released binary at a wrong host while tests compare against the constant.
- **A chunk is capped by the target's `limits.import_bytes`, never above the contract's 32 MiB import limit (`migrateChunkFallback`), which is also the cap when the target names none.**
  One request to the target is bounded at 5 minutes because a chunk can be 32 MiB.
  The export page size is 500, the export route's maximum.
- **Each export page is copied into a file in the cache directory and its trailer verified before any record of it is sent.**
  Nothing of a page that fails verification reaches the target, and no request to the target holds the source stream open.
- **`advance` refuses a record id that does not follow the previous one.**
  Paging after the last id seen relies on the export's ascending id order.
- **Record lines are added to a chunk byte for byte, unchanged.**

## Read commands

- **A filter flag that is not given is never sent.**
  The server rejects empty parameter values.
- **A given `--limit` is always sent, 0 included, so the server names a bad value; only `--all`'s page size is implicit.**
- **`list` prints its header only after the first page arrives, so a failed request prints nothing on stdout.**
- **Human and TSV output replace C0 controls other than line feed, DEL and C1 controls with U+FFFD (`safe`, `clean`).**
  Nothing a submitter wrote may drive the reader's terminal.
- **In `parseInterleaved`, a `--` consumed as a string flag's value is a value, not the end of the flags (`flagsTerminated`).**

## Processing commands

- **In a batch mark body a nil field is omitted and a given empty value is sent, which clears `verdict`, `ref` or `processed_by` (`batchMark`).**
- **`rekind` derives the new submission's key from the original's uid, so a rerun is a duplicate, and leaves `schema_version` for the server to infer.**
- **`rekind` overwrites an existing mark on the original only when it is `duplicate`.**
  A `duplicate` mark is a rerun of `rekind` itself; any other mark is a processing decision `rekind` must not overwrite.

## submit review

- **`submit review --sweep` skips run directories whose `run_ts` is less than two hours old (`sweepMinAge`).**
  Younger runs belong to the review runner's scoring hook to submit.
- **`run_ts` in `meta.json` is read in the runner's local time (`reviewLocation`).**
- **A run whose `run_ts` another run directory beside it shares is skipped (`timestampAmbiguous`).**
  `scorecards.tsv` rows are keyed by `run_ts` alone.
- **Anything that would make the write-once key hold an untrustworthy run is a skip, not a submission; garbled timing columns are only dropped with a warning (`buildReview`).**
- **The files `--include-outputs` sends are size-checked before anything is read, and a running total over the body limit is a skip (`readOptional`).**
- **A run directory is resolved to an absolute path before use.**
  `.` and relative paths then name the same basename and ledger as a sweep does.
- **The `.submitted` marker is written after `submitted`, `duplicate` or `mismatch`, and never on a dry run.**
  In each of those the server already holds a submission under the run's key, so a sweep must not send the run again.
- **The marker is written through a temporary file and a rename, so a symlink named `.submitted` is replaced, never followed.**

## serve and the router

- **`serve` checks its command line before anything else, so a mistyped one never starts a listener.**
- **Commands parse with a flag set that returns errors and prints nothing itself (`newFlagSet`); `run` reports each error once.**
  A failure a command already printed in its own format is wrapped as `errReported`, and `run` adds nothing to it.

## report

- **`report render --open` passes the opener an absolute path.**
  An absolute path never starts with `-` and never reads as a URI scheme to the opener.

## Server setup files

- **`serve --init` writes `serve.env` before `api-key`.**
  `serve.env` does not depend on the key.
  Without `--force`, a failed key write removes the new `serve.env`, so a failed run leaves nothing behind.
  With `--force`, the old key stays in place on a failed key write and the replaced `serve.env` names the same files, so the pair still works.
  Applies to `runServeInit`.
- **`checkSafePath` accepts only letters, digits and `/ . _ - + @ , =` in a server file path.**
  The server files are sourced by `sh`, read by systemd, and written unquoted into the plist and the compose YAML.
  Docker splits a volume spec on `:`.
- **`--image` additionally accepts `:`.**
  An image reference needs `:` for its tag or digest.
- **Without `--image`, `server install --compose` uses the binary's own version as the image tag only when `isImageVersion` accepts it: a release, or a release candidate with prerelease exactly `rc.N`, and no build metadata.**
  Only those versions name a published image tag; any other version is refused.
- **`server install --launchd` creates the log directory only after the plist is placed.**
  A refused run then leaves nothing behind.
- **`server install` checks the key file but never reads it, and no file it writes holds the key.**
  The systemd unit takes its environment from `serve.env`, which names the key file; the plist copies only the three `serve.env` values; compose mounts the key as a file secret.
- **`readServeEnv` stores the listen port normalised (`strconv.Itoa` of the parsed value).**
  A spelling such as `+8080` or `08080` must never reach the compose port mapping.
- **`yamlString` writes a Compose value as a JSON string with every `$` doubled.**
  A JSON string is a valid YAML double-quoted scalar, and Compose turns `$$` back into `$`, so Compose interpolates nothing.
- **`wiredExecutable` tries every `PATH` directory for an `agentfeedback` symlink to the running binary, not only the first hit.**
  On Linux `os.Executable` is already resolved, and a stale copy earlier on `PATH` must not hide the link.
  When no such link exists the resolved path is used, so an entry keeps working when an unrelated symlink that pointed at the binary is moved.
- **`binaryPath` passes over a link that fails the safe-character check for the resolved path instead of refusing the install.**
  A unit, a hook command and a backup command hold the path unquoted.
- **`instructionsValue` accepts `MCP_INSTRUCTIONS` only as one single-quoted line with no single quote, backslash or control character inside.**
  A POSIX shell and a systemd `EnvironmentFile` both read that form as the text between the quotes, with no expansion.
  A backslash is refused because systemd treats it as an escape there and the shell does not.
  No control character may appear, so nothing can end the value early.

## Sessions commands

- **The `sessions_list` tool refuses a relative `projects` entry instead of resolving it.**
  The MCP server's working directory is not the caller's, so a relative path would name another project.
- **`sessions list` still lists local sessions when the pushed-revision lookup fails, leaving that column empty, but always prints the failure on stderr.**
  Local discovery does not depend on a usable upload destination, and the lookup failure must never be hidden.
- **`sessions push` builds its own `client.New` and never uses `apiClient`.**
  In remote mode `apiClient` triggers the automatic sweep, which would start a second push from inside this one; its local-mode start-up pass never applies, because push refuses local mode first.
- **`openSessionsDB` opens the data-directory database in both modes and runs no start-up pass.**
  Session state is local and never sent to a server.

## Submit and flush

- **`--stdin` reads at most `envelope.BodyLimit + 1` bytes (`stdinMax`).**
  One byte over the body limit is enough to know the body is too large.
- **When the client cannot be set up, `send` echoes the body on stderr and still ends with exactly one outcome line.**
  The body may have come from stdin and is gone with this process, so the echo is the only copy left for recovery.
- **The narrowing gate runs before anything reads or checks the input.**
  A switched-off directory gives `disabled` whatever stdin holds.
  With `--context-from` the gate checks the session's working directory, not this process's.
- **A submit body is built in this precedence: flags over stdin over the environment and the config file over collected context; `--context-from`'s members go over all of those, and `--context` pairs go over everything.**
  Within `context`, stdin keys win over collected ones.
  Applies to `buildEnvelope`.
- **A body with no `payload` and no member the server would move into one gets an empty `payload` from the client.**
  The client sends `{}` rather than leave the server to emit a `payload_inferred` warning.
- **The CLI edits a stdin body as an ordered list of raw members (`rawObject`), never as a decoded map.**
  Numbers, unknown members and their spellings pass through byte for byte.
  `get` returns the last value of a duplicated name, as the server reads it; `set` replaces the first member of that name and drops the later ones.
- **`flush` does not run the start-up pass.**
  The flush is itself that pass; [operate.md](../operate.md#file-inbox) lists the commands that run it.
- **A local-mode `flush` with an empty spool and no inbox file returns without opening the local database.**
  Opening it, and on a fresh machine creating it, would be a side effect of a no-op.
  Any spool entry, due or not, bound here or elsewhere, is still reported by the flush itself.
- **`flush --hook` in local mode opens no database and does nothing.**
  It can then neither race the command's exit nor wait out a busy database past the harness's hook budget.
  The next local-mode command that runs the start-up pass delivers the spool and the inbox.

## Schema skew

- **A command that meets a local database written by a newer binary appends an error line to the client log whose reason starts with the fixed `schemaTooNewReason` prefix.**
  A hook that exits 0 and prints nothing leaves that line as the only trace of the version skew.
  The fixed prefix makes the line findable without parsing the message.
  Applies to `logSchemaTooNew`.

## Skill renders

- **`skill render` into `--out` requires a directory that does not exist or is empty, renders beside it and renames into place.**
  A render never mixes with other files, and a failed render leaves nothing behind.
  Applies to `renderDir` and `renderInto`.
- **`renderInto` sets each file's mode with `os.Chmod` after `os.WriteFile`.**
  `WriteFile`'s mode passes through the umask; the render's mode must not.
- **`skill` parses flags wherever they appear among the positional arguments (`parseInterspersed`).**
  The documented form `skill render prompt --server URL` puts the flag after the positionals.

## UI

- **On shutdown `serveUI` cancels session initialization, then drains the session readers before invocation cleanup closes their shared local database.**
- **`serveUI` caches only a successful sessions initialization.**
  A corrected config or a transient open failure must not require restarting the UI.
- **Only the server URL's host reaches the UI page (`uiServerHost`).**
  No credentials, path or query of the configured URL are shown.

## Install manifest compatibility

- **A manifest written by another version that names triage files this binary does not have is still valid.**
  A non-triage item beneath a triage directory is refused.

## Test fixtures

- **The Codex golden store records a fixed working directory that does not exist.**
  Spans of entries without an id are line offsets, which a working directory of varying length would move.
  Applies to `sessionsgolden_codex_test.go`.
- **The omp test journals are synthetic and follow omp's version-3 `SessionHeader`/`SessionMessageEntry` in `packages/coding-agent/src/session/session-entries.ts` and the message types in `packages/ai/src/types.ts`, upstream `f2ee6ba9b3e00b379c7c12b9d99ef6369fd08f3f`.**
  No source session data is included.
  Applies to `sessionsomp_test.go`.
- **The session-push wire goldens replace machine-dependent sizes and hashes only after their relationships have been checked; corpus metadata is kept.**
  Applies to `sessionspush_golden_test.go`.
- **`deadURL` keeps its reserved port, and a server started later by `stub`, `flushServer` or `liveServer` listens on it.**
  Spooled entries are bound to the server URL, so they must be bound to the server that later delivers them.
- **`copyFixture` keeps the review run directory's basename.**
  The basename is part of the review key.
- **`reviewTestdata` is an absolute path.**
  The submit tests change the working directory.
- **`scrubAWS` is the documented example AWS access key id, not a credential.**

## backup

- **`backup` refuses an existing destination, and a backup taken while the database is being written is a consistent database holding a snapshot between the row counts before and after.**
  A backup command that clobbers an existing backup is a data-loss command.
