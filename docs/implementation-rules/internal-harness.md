# Implementation rules: internal/harness

The rules the code of `internal/harness` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/harness`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Manifest compatibility

- **`LoadManifest` merges a legacy `opencode` record into `opencode-v1` and refuses the manifest when the two records disagree on mode, binary, reminder, docs or triage.**
  Both records own wiring on disk, so silently dropping either one would leave entries uninstall can no longer find.
- **A CLI-mode record without its own `Binary` runs the manifest-wide `Binary` as loaded.**
  Records written before records carried their own binary name only the manifest-wide one, and a later run overwrites it.
- **A manifest without `gemini_cli_home` means Gemini CLI was installed into `~/.gemini`.**
  Builds that wrote no `gemini_cli_home` always used `~/.gemini`, so later runs keep that location even with `GEMINI_CLI_HOME` set.
- **A manifest without `claude_config_dir_set` counts `CLAUDE_CONFIG_DIR` as set exactly when the recorded `claude_config_dir` is not `~/.claude`.**
  Such a manifest names another directory only when the variable was set at that install.
  Applies in `withRecorded`.
- **A Claude Code MCP item recorded without a URL or a command matches any `agentfeedback` entry in `.claude.json`.**
  Older manifests did not record which entry they added.
  Applies in `claudeMCP.is`.
- **`SpawnErrorPath` keeps the file name `opencode.spawn-error.json` for `opencode-v1`.**
  Plugins already installed write the error file at that location.

## Manifest safety

- **`validateManifest` refuses a manifest that names any path install never writes under the current environment.**
  Without it, an edited manifest could point uninstall at an arbitrary file.
  The exception is the `agentfeedback-docs` and `agentfeedback-triage` skill trees: any clean absolute path beneath one of their directories is accepted, but only as a `KindSkillFile` item of that tree's role, because those trees' files follow the binary's version.

## Run ordering

- **`Run` refuses a relative `CLAUDE_CONFIG_DIR` or `CODEX_HOME` before it applies the manifest's recorded homes.**
  The recorded homes would otherwise mask the relative environment override.
- **`order` moves the steps that run `claude` commands ahead of every file step.**
  `claude mcp add-json` reporting the name as taken is a refusal that can only come while applying, so it must come before any file of the run is written.
- **`claudeForeign` only reads `.claude.json`; when the file cannot be read, `claude mcp add-json` reporting the name as taken is the fallback check.**
  Claude Code owns `.claude.json`.
  When `claudeEntry` cannot read or parse it, the entry is assumed to be as the manifest records it.
- **Removals are planned before additions.**
  A replaced entry is then removed before its successor is added.
- **A run that found no manifest and stopped before changing anything else (a `claude` refusal) deletes the manifest it wrote first, and the directories that write created.**
  A run that changed nothing leaves nothing behind.
- **Every file a harness recorded is settled at uninstall, even one whose entries are all gone already.**
  Otherwise a file record or backup could outlive its entries.
- **A run that leaves a file exactly as it found it keeps the file's recorded hash.**
  A later edit outside the section must still read as a change by someone else.
- **Directories install created are removed deepest first, whatever order the manifest recorded them in.**
  An adopted skill directory's directories are recorded after the ones a run creates beneath it.

## Skill directories and status

- **No two harnesses share a skills directory, except the two OpenCode variants.**
  The whole-file skill items (the skill, the docs and the triage skills) would otherwise be claimed by two records.
  The OpenCode variants share one directory by design, and installing either removes the other's record first.
- **Status keys the OpenCode columns on the manifest record, not on the files.**
  `opencode-v1` and `opencode-v2` write the same plugin file.
- **Status takes the MCP column and the binary from the recorded MCP item, not from the record's `Binary`.**
  The record's `Binary` lags behind the items while a switch between a URL and a stdio entry is partly applied.
  Without CLI-mode hooks or a stdio entry no binary runs, so none is shown.
- **A skill directory whose expected tree cannot be computed is noted, never reported as `external`.**
  An unknown status is not evidence that the directory is someone else's.
- **`pluginSkill` treats a Claude Code plugin as enabled unless `enabledPlugins` in `settings.json` sets its key to `false`, and counts only an install record with `"scope": "user"`.**
  `claude plugin disable` writes `false`, and install writes `true`.
  A `settings.json` that cannot be read disables no plugin.

## OpenCode version probe

- **`probeOpenCodeMajor` runs `opencode --version` with `AGENT_FEEDBACK_API_KEY` and `API_KEY` unset.**
  Version probing never hands the API credential to another program.
- **`WithOpenCodeVersionCache` is called after `Exec` and `LookPath` are configured, and again after either is replaced.**
  The cache probes once and is shared by every copy of the `Env`.
  Only production environments opt in; a test `Env` built by hand probes its current `Exec` on every call.

## Generated plugins

- **The shared plugin helper never throws: `run` resolves with the hook's stdout, or with `""` on a timeout or any failure.**
  A plugin failure must never break the harness.
  Only a failure to start the hook is written to the spawn-error file for `doctor`.
- **The Cline plugin keeps the session id and `cwd` in module-level variables.**
  Cline loads a fresh plugin worker for each session.
- **The OpenCode 2 plugin is a plain `{ id, setup }` default export.**
  `Plugin.define` is the identity, so the plugin needs no dependency.
- **The OpenCode 2 plugin handles each turn-end event once, in the first instance that resolves the session's directory, deduplicated by event id.**
  The event stream reaches every loaded location instance of the plugin, so each turn end arrives once per instance with the same event id.
  The set of seen ids is bounded at `SEEN_MAX` (`256`), oldest dropped first.
- **The OpenCode 2 plugin runs the turn-end hook with the session's own directory, and skips the event without claiming it when that directory cannot be resolved.**
  The instance's location may belong to another project.
  A hook run without a `cwd` would consume the pending note undelivered; leaving the event unclaimed lets an instance that resolves it still deliver.
- **The OpenCode 2 tool hook uses the instance's `ctx.location.directory` as `cwd`.**
  The tool hook is session-scoped: it fires in the instance that owns the session, so that location is the session's directory.
- **The OpenCode 2 plugin delivers the note as the session instructions entry `agentfeedback`.**
  An instructions entry reaches the next model request once without a model call, while `session.synthetic` or a prompt would loop the agent or hold `opencode run` open.
- **A failure in the OpenCode 2 `setup` or a dead event stream is not recorded as a spawn error.**
  Neither is a failure to start the hook; `doctor` shows a dead stream as a stale "hook last ran at".

## JSON editor

- **The JSON editor refuses a document with the same key twice in one object (`DuplicateKeyError`).**
  Harnesses disagree on which copy wins, so no edit can be known to take effect.

## Sections and TOML blocks

- **A line begins a section only when `sectionBegin` is followed by a space or by `-->`.**
  A longer word such as `agentfeedback:beginner` is not a marker.
  Applies in `isBeginMarker`.
- **A marked TOML block whose end marker is gone is a refusal, never a truncation.**
  Where the block ends is unknown, so nothing is removed.
  Applies in `withoutMarked` and `noEndMarker`.

## Lock

- **On a platform outside `linux`, `darwin` and the BSDs, `Lock` takes no lock.**
  Install is not supported there.
  Applies in `lock_other.go`.
