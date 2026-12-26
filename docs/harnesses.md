# Wire the harnesses

`agentfeedback init` sets up a machine whose coding agents should file feedback, and `agentfeedback install` wires its harnesses alone.
This doc covers both commands, what they write into each harness, the hook and its nudge, and how install edits, records and refuses files.
Read it when you install, check, change or remove the wiring of a harness.

| Section | Read when |
|---|---|
| [Set up a machine with init](#set-up-a-machine-with-init) | You set a machine up in one pass: where reports go, the harnesses, the check |
| [Wire harnesses with install](#wire-harnesses-with-install) | You need the `install` and `uninstall` commands, the harness names, or the JSON outcome |
| [OpenCode V1 and OpenCode 2](#opencode-v1-and-opencode-2) | You wire OpenCode, or filter feedback by its harness name |
| [The rule section, its check and the project pointer](#the-rule-section-its-check-and-the-project-pointer) | You need what is written into an instruction file, `install --check` or `install --project` |
| [The install list, and Windows](#the-install-list-and-windows) | You read `install --list`, or wire a harness by hand on Windows |
| [The harness table](#the-harness-table) | You need the detection, file paths, hook events or MCP entry of one harness, the session-start hook (`--with-reminder`), or which modes it refuses |
| [The hook and its nudge](#the-hook-and-its-nudge) | You need what `agentfeedback hook` counts, says, sends and stores, its time limits, or the `[detect]` settings |
| [Install options](#install-options) | You use `--docs`, `--with-triage`, `--mcp` or `--server` |
| [How install edits, records and refuses](#how-install-edits-records-and-refuses) | Install refused a file, or you need what it backs up, locks and records and what uninstall restores |
| [Harness-specific locations and notes](#harness-specific-locations-and-notes) | A harness keeps its files in a directory set by a variable, or you wire Claude Code, Codex or Cursor |
| [Verification status](#verification-status) | You need how far the wiring of a harness was checked |

## Set up a machine with init

On every machine whose coding agents should file feedback, with the `agentfeedback` binary installed, `agentfeedback init` does the whole setup in one pass: where reports go (local unless a server is named; `config.toml` is written only for a server), the harnesses (all detected by default), the `doctor --e2e` check, and the next steps:

```bash
agentfeedback init                               # on a terminal: asks local or a server URL, then which harnesses
agentfeedback init --yes                         # no questions: local, every detected harness
agentfeedback init --server URL --key-from-stdin --harnesses claude-code,codex   # a server, its key on stdin
agentfeedback init --yes --no-hooks              # the skill and the rule, no hooks; --mcp an MCP entry instead, as install --mcp
```

On a terminal, a server's key is asked without echo (Enter skips it, and the check then waits for it).
A configured server is kept: `init --local`, a different `--server` and `--key-from-stdin` are refused, and an existing `config.toml` is never edited.
With no server configured but one recorded by an earlier `install --server`, Enter at the prompt keeps it, and without a terminal `init` needs `--server` or `--local`.
The configuration is written after the wiring, so a refused run leaves none behind.
`--json` prints one object (`status`, `mode`, `server`, `config`, `data_dir`, `database`, `harnesses`, `hooks`, `e2e`, `restart`, `next`).
`init` never writes a repository's instruction file (`install --project` does).

## Wire harnesses with install

`install` wires the harnesses alone, against the configured server or local mode:

```bash
agentfeedback install                            # list the harnesses: detected, mode, skill, mcp, hook, reminder, docs, triage, rule; changes nothing (also --list, --json)
agentfeedback install all                        # every detected harness: the skill, hooks running agentfeedback hook, a session-start hook running agentfeedback prime, the rule in the global instruction file, and the agentfeedback-triage skill
agentfeedback install claude-code --with-reminder=false   # without the session-start hook
agentfeedback install claude-code --with-triage=false     # without the agentfeedback-triage skill
agentfeedback install claude-code --no-hooks     # no hooks at all, the session-start one included: the skill and the rule
agentfeedback install --check                    # is the rule section current in each detected or recorded harness? changes nothing; exit 3 when one is missing or stale
agentfeedback install --project --yes            # the pointer section in this repository's AGENTS.md (or CLAUDE.md); --uninstall removes it
agentfeedback prime                              # the short guidance the session-start hook prints (--format cursor: Cursor's JSON; --full: the whole guidance)
agentfeedback install opencode-v1 --mcp          # an MCP entry instead of the skill and the hook: stdio, agentfeedback mcp for local, agentfeedback mcp --server URL for a server
agentfeedback install claude-code --docs         # also the agentfeedback-docs skill: the reference docs, schemas and OpenAPI document for integrators and operators
agentfeedback install all --dry-run              # print every file that would change, change nothing
agentfeedback uninstall all                      # remove exactly what install added
```

Harnesses: `claude-code`, `codex`, `cursor`, `opencode-v1`, `opencode-v2`, `omp`, `pi`, `copilot`, `antigravity`, `devin`, `kiro`, `cline`, `amp`, `vscode`, `gemini-cli`.
A harness counts as detected when its binary is on `PATH` or its directory exists, with the [OpenCode version check](#opencode-v1-and-opencode-2); a named harness that is not detected is wired anyway, with a note.
`all` is every detected harness plus any named beside it.
Unknown names exit 2.
The last stdout line is a JSON outcome (`status` `installed`, `unchanged`, `uninstalled`, `dry_run` or `error`, `harnesses`, `changed`, `backups`, `next`); progress goes to stderr.
Running install twice changes nothing the second time (`unchanged`); a changed mode, binary path, server, `--with-reminder`, `--with-triage`, `--no-hooks` or `--docs` replaces what the previous run added.

## OpenCode V1 and OpenCode 2

OpenCode V1 is `opencode-v1` and OpenCode 2 is `opencode-v2`; both read `opencode --version`.
V1 is detected on major 1, or with no binary and an existing OpenCode directory; V2 only on major 2 (the directory alone never detects it).
`opencode` is an input alias: `install`, `init`, `install --check` and the manual steps resolve it by the detected major (V1 when the version is 1.x, V2 when 2.x); `uninstall opencode` removes the variant the manifest records.
An unreadable or unrecognized version, or a major other than 1 or 2, detects neither: `install opencode` then writes nothing and warns, and naming a variant wires it with a not-detected note.
The two variants share the OpenCode directory (skill, `AGENTS.md` section, `opencode.json(c)`, plugin file), so they are never installed together: installing one first removes the other's wiring in the same run, with a note, and naming both in one command is refused.
The replacement is one run: a refusal in either half writes nothing.
`doctor` flags V1 wiring beside a 2.x binary (and V2 wiring beside a 1.x binary) and recommends installing the matching variant.
Manifest entries written under `opencode` are read as `opencode-v1`.

On OpenCode 2 the plugin counts failed `shell` commands on `ctx.tool.hook("execute.after")` and delivers the note when a turn ends (`session.execution.succeeded`, failed or interrupted; OpenCode 2 does not emit `session.idle`) as the session instructions entry `agentfeedback`, which the model reads once at its next step without an extra model turn.
That instructions API is experimental in OpenCode 2.2.6.
`opencode mcp list` in 2.2.6 does not show configured servers; the entry still connects (its tools are offered inside OpenCode's `execute` tool).

New feedback from OpenCode V1 uses `harness: opencode-v1`, from OpenCode 2 `harness: opencode-v2`.
Stored feedback is write-once: older `harness: opencode` submissions keep that value.
Feedback filters and groupings use the stored value, so query both names when reviewing history across the rename.

## The rule section, its check and the project pointer

- **The rule.**
  In CLI mode install writes one section into each harness's global instruction file (the [Rule column](#the-harness-table)): a begin marker `<!-- agentfeedback:begin v=<skill version> hash=<16 hex digits> -->`, `## AgentFeedback` with one rule (surface friction; run `agentfeedback prime` when unsure how), and `<!-- agentfeedback:end -->`.
  It is appended after one blank line, backed up and recorded like every other file.
  The text between the markers is install's: a run replaces a section that is stale (another version), edited or unrecorded where it stands, and uninstall removes it by its markers, edited or not, with the blank line before it; a file with two sections, or a begin marker without its end, is refused (uninstall leaves it as it is, noted).
  `antigravity` and `gemini-cli` share `~/.gemini/GEMINI.md` unless `GEMINI_CLI_HOME` is set: one section, removed with the last of the two.
  `--mcp` writes no rule.
- **`--check`.**
  `install --check [all|<harness>...] [--project] [--json]` reads the global instruction files (at the locations the manifest records) and prints, per harness, `current`, `stale` (a section other than the one this binary writes), `missing` (no section, or no file), or `-` (no global file: `cursor`, `vscode`; or a harness the manifest records with `--mcp`);
  with no names, the detected and recorded harnesses.
  It writes nothing and takes no lock.
  `--json` prints `{"status":"current"|"not_current","harnesses":[{"name","file","rule"}]}`, plus `project` with `--project`, and `warnings` when a named `opencode` could not be resolved to a variant (exit 1 when it was the only name).
  Exit 0 when every section is current, 3 when one is missing or stale (`-` does not count), 1 on an error, 2 on usage.
- **`--project`.**
  `install --project [--yes] [--uninstall] [--dry-run]` writes the pointer section (the same markers; "if the `agentfeedback` command is installed, run `agentfeedback prime`") into the repository holding the working directory (the nearest ancestor with `.git`): `AGENTS.md`, else `CLAUDE.md` when only that exists, else a new `AGENTS.md`.
  On a terminal it asks first, naming the repository and the file; elsewhere it refuses without `--yes`.
  A section already there is replaced in place; `--uninstall` removes it and deletes the file only when not a byte is left.
  A symbolic link or other non-regular file is refused, and so is a file that changed between the read and the write.
  It writes atomically, takes no backup, never runs git and never reads or writes the manifest; harness names (allowed with `--check`) and `--mcp` exit 2.
  Commit the file yourself.

## The install list, and Windows

The list (`--list`, or no harness named) shows, per harness wired with the skill and hook, the binary its hook runs and that binary's version (`binary`, `binary_version`; `missing` when the file is gone, `unknown` when it does not answer `version --json`).
An MCP entry reads `stdio` or `url` in the `mcp` column; a stdio entry shows the binary it runs, a URL entry none.
`install` warns on stderr and in the outcome's `warnings` when the binary it wires is not the `agentfeedback` on `PATH`, or none is on `PATH`: agents run the one on `PATH` and hooks the one wired, and the newer of two binaries makes the older one fail on the local database (see [Upgrading and downgrading](operate.md#upgrading-and-downgrading)).

On Windows `install` and `uninstall` refuse (exit 2).
`install` (`--list` included) prints the manual steps for each detected harness, or each named one, on stderr and in the outcome's `manual` list: the skill path and a PowerShell command that writes it (`agentfeedback skill render skill-md`, as UTF-8;
none for `vscode`, which has no skill path), the MCP entry (file, key and value): the stdio entry (`mcp` for local, `mcp --server <URL>` for a server; the URL entry for a server only when the binary's path cannot be resolved), and the instruction-file text (`agentfeedback skill render agents-md`).
Hooks are not wired on Windows; undo the steps by hand.

## The harness table

<!-- harness-table:begin: generated by go test ./internal/harness -run TestDocsHarnessTable -update -->
| Harness | Detected by | Skill | Hook (default) | Reminder | Rule | MCP entry (`--mcp`) | Verified |
|---|---|---|---|---|---|---|---|
| `claude-code` | `claude`, `$CLAUDE_CONFIG_DIR` (default `~/.claude`) | `<claude config>/skills/agentfeedback/SKILL.md` | `<claude config>/settings.json` `hooks.PostToolUseFailure` (note) and `hooks.Stop` | `hooks.SessionStart` runs `agentfeedback prime` | `<claude config>/CLAUDE.md` | `claude mcp add-json agentfeedback ... --scope user` | live-checked 2026-10-07 |
| `codex` | `codex`, `$CODEX_HOME` (default `~/.codex`) | `~/.agents/skills/agentfeedback/SKILL.md` | `<codex home>/hooks.json` `hooks.Stop` (flush only) | `hooks.SessionStart` runs `agentfeedback prime` | `<codex home>/AGENTS.md` | marked `[mcp_servers.agentfeedback]` block in `<codex home>/config.toml` | documented 2026-10-07 |
| `cursor` | `cursor-agent`, or an `agent` that resolves into a Cursor install; `~/.cursor` | `~/.cursor/skills/agentfeedback/SKILL.md` | `~/.cursor/hooks.json` `hooks.postToolUseFailure` (note), `hooks.stop` and `hooks.sessionEnd` | `hooks.sessionStart` runs `agentfeedback prime --format cursor` | none: Cursor's User Rules live in its settings UI, not in a file | `~/.cursor/mcp.json` `mcpServers.agentfeedback` | fixture-tested 2026-11-10 |
| `opencode-v1` | `opencode` reporting 1.x, or `${XDG_CONFIG_HOME:-~/.config}/opencode` with no binary | `<opencode>/skills/agentfeedback/SKILL.md` | plugin `<opencode>/plugins/agentfeedback.js` (on `tool.execute.after` for `bash`, and `session.idle`, which delivers the note) | not supported | `<opencode>/AGENTS.md` | `mcp.agentfeedback` in the first of `opencode.jsonc`, `opencode.json` that has an `mcp` member, else an existing `opencode.jsonc`, else `opencode.json` | live-checked 2026-10-07 |
| `opencode-v2` | `opencode` reporting 2.x | `<opencode>/skills/agentfeedback/SKILL.md` | plugin `<opencode>/plugins/agentfeedback.js` (on `ctx.tool.hook("execute.after")` for `shell`, and `session.execution.succeeded`, which delivers the note as a session instructions entry) | not supported | `<opencode>/AGENTS.md` | `mcp.servers.agentfeedback` in the first of `opencode.jsonc`, `opencode.json` that has an `mcp` member, else an existing `opencode.jsonc`, else `opencode.json` | live-checked 2026-11-09 |
| `omp` | `omp`, `~/.omp` | `~/.omp/agent/skills/agentfeedback/SKILL.md` | extension `~/.omp/agent/extensions/agentfeedback.ts` (on `tool_result` errors, with the note, and `agent_end`, not for subagents) | not supported | `~/.omp/agent/AGENTS.md` | `~/.omp/agent/mcp.json` `mcpServers.agentfeedback` | documented 2026-10-07 |
| `pi` | `pi`, `~/.pi` | `~/.pi/agent/skills/agentfeedback/SKILL.md` | extension `~/.pi/agent/extensions/agentfeedback.ts` (on `tool_result` errors, with the note as a next-turn message, and `agent_settled`) | not supported | `~/.pi/agent/AGENTS.md` | `~/.pi/agent/mcp.json` `mcpServers.agentfeedback`; needs pi 0.99.0 or later | documented 2026-10-07 |
| `copilot` | `copilot`, `$COPILOT_HOME` (default `~/.copilot`) | `$COPILOT_HOME/skills/agentfeedback/SKILL.md` | file `$COPILOT_HOME/hooks/agentfeedback.json` (`postToolUseFailure`, with the note on exit 2, and `agentStop`) | not supported | `$COPILOT_HOME/copilot-instructions.md` | `$COPILOT_HOME/mcp-config.json` `mcpServers.agentfeedback` | documented 2026-10-07 |
| `antigravity` | `agy`, `~/.gemini/antigravity-cli` or `~/.gemini/antigravity` | `~/.gemini/config/skills/agentfeedback/SKILL.md` and `~/.gemini/antigravity-cli/skills/agentfeedback/SKILL.md` | `~/.gemini/config/hooks.json` `agentfeedback` (on `PostToolUse`, `PreInvocation`, which delivers the note, and `Stop`) | not supported | `~/.gemini/GEMINI.md` (shared with gemini-cli unless `$GEMINI_CLI_HOME` is set) | `~/.gemini/config/mcp_config.json` `mcpServers.agentfeedback`; a URL entry's key reference in the header may not be expanded | documented 2026-10-07 |
| `devin` | `devin`, `~/.config/devin` | `~/.config/devin/skills/agentfeedback/SKILL.md` | `~/.config/devin/config.json` `hooks.PostToolUse` (failed responses, with additional context) and `hooks.Stop` | not supported | `~/.config/devin/AGENTS.md` | `~/.config/devin/mcp_config.json` `mcpServers.agentfeedback` | documented 2026-10-07 |
| `kiro` | `kiro-cli`, `~/.kiro` | `~/.kiro/skills/agentfeedback/SKILL.md` | none | not supported | `~/.kiro/steering/AGENTS.md` | `~/.kiro/settings/mcp.json` `mcpServers.agentfeedback` | documented 2026-10-07 |
| `cline` | `cline`, `~/.cline` | `~/.cline/skills/agentfeedback/SKILL.md` | SDK/CLI plugin `~/.cline/plugins/agentfeedback.ts` (`afterTool` errors via `appendContext`, and `afterRun`); not VS Code/JetBrains | not supported | `~/.cline/rules/agentfeedback.md` | `~/.cline/data/settings/cline_mcp_settings.json` `mcpServers.agentfeedback`; a URL entry's key reference in the header may not be expanded | documented 2026-10-07 |
| `amp` | `amp`, `<xdg>/amp` (`<xdg>` is `${XDG_CONFIG_HOME:-~/.config}`) | `<xdg>/amp/skills/agentfeedback/SKILL.md` | plugin `<xdg>/amp/plugins/agentfeedback.ts` (`tool.result` errors, preserving the failed result and appending the note, and `agent.end`) | not supported | `<xdg>/amp/AGENTS.md` | `amp.mcpServers` member `agentfeedback` in `<xdg>/amp/settings.jsonc` when it exists, else `settings.json` | documented 2026-10-07 |
| `vscode` | `code`, `<Code/User>`: `<xdg>/Code/User` on Linux, `~/Library/Application Support/Code/User` on macOS | none: VS Code reads the skill the `copilot` or `claude-code` adapter installs | none | not supported | none: VS Code has no CLI mode | `<Code/User>/mcp.json` `servers.agentfeedback` | documented 2026-10-07 |
| `gemini-cli` | `gemini` (`~/.gemini` is shared with antigravity unless `$GEMINI_CLI_HOME` is set) | `$GEMINI_CLI_HOME/.gemini/skills/agentfeedback/SKILL.md` (default `~/.gemini/skills/agentfeedback/SKILL.md`) | none | not supported | `$GEMINI_CLI_HOME/.gemini/GEMINI.md` (default `~/.gemini/GEMINI.md`) | none | documented 2026-10-07 |
<!-- harness-table:end -->

- **Hooks.**
  Every hook runs `agentfeedback hook <harness> <event>` on the events in the table; `codex` gets the end-of-turn hook only, which flushes and can trigger the [session sweep](sessions.md#automatic-sweep); `kiro`, `vscode` and `gemini-cli` get none yet.
  Devin counts only explicitly unsuccessful tool responses.
  Amp preserves the failed result and appends the note to its error; cancelled results do not count.
  Cline adds model-visible context without replacing the result, and its subprocess budget is two seconds, below the SDK's three-second hook deadline.
  No new hook registrations are needed for the sweep.
  After upgrading from a release that wired `flush --hook`, run `agentfeedback install <harness>` again: the older entries are replaced, and `agentfeedback doctor` names each harness that still runs one.
  The session-start hook (on by default, `--with-reminder=false` leaves it out) runs `agentfeedback prime`, which prints short guidance (the triggers, the one command and a pointer to the skill, under 1,200 bytes) for the harness to add to the session; `prime --full` prints the skill's whole CLI text, and install wires it for a harness without a skills directory;
  Cursor's runs `prime --format cursor`, which prints `{"additional_context": ...}`.
  A rerun replaces the `skill reminder` entry older installs wired; `skill reminder` still works.
  It is supported on `claude-code`, `codex` and `cursor` only; elsewhere an explicit `--with-reminder` is noted and skipped.
- **Refused modes.**
  `vscode` has no skill directory of its own (VS Code reads the skill the `copilot` or `claude-code` adapter installs), so `install vscode` without `--mcp` is refused.
  `gemini-cli` has no MCP entry, so `install gemini-cli --mcp` is refused.
  `install all` leaves such a harness out with a note instead of refusing.
- **MCP header variables.**
  Antigravity and Cline document no environment-variable syntax for MCP headers.
  A URL entry (only the manual steps write one, when the binary's path cannot be resolved) references `${AGENT_FEEDBACK_API_KEY}`, and a note says to check the connection: a 401 means the reference was not expanded.
- **The registry.**
  Install also records, per harness, the instruction files, hook events, MCP entry forms, session store locations and caveats.
  `install --list --json` prints each harness's `verification` (`level`: `documented`, `fixture-tested` or `live-checked`; `date`; `note`), and the table's `VERIFIED` column shows level and date.

## The hook and its nudge

- **The hook.**
  `agentfeedback hook <harness> <event>` reads the event's payload from stdin (at most 1 MiB) and nothing else: never the transcript or any other file the payload names.
  It counts the failed tool calls of each session and, when they pile up, gives the agent one short note that it can file a friction report (`agentfeedback submit friction ... --context origin=hook-nudge --context session_id=<id> --context session_harness=<harness>`) or ignore it.
  The note is given when, since the last note, one tool failed `same_tool` times, one command (whitespace collapsed) failed `same_command` times, or `session_failures` tool calls failed;
  at most `max_per_session` notes per session, `interval_minutes` apart, and none once the session filed a friction report (the client leaves an empty marker `filed/<digest of the session id>` in the cache directory when it logs a friction report with a `session_id` context as submitted, duplicate, spooled or flushed).
  Successful `submit_feedback` calls through `agentfeedback mcp` also leave that marker, both locally and when relaying to a server, using the submitted or locally resolved session.
  The server's HTTP `/mcp` never writes a client's marker.
  Recognized aborts, permission denials and the agentfeedback commands and MCP tools themselves are not counted.
  Pi skips aborted and blocked calls before `tool_result`; the extension also checks `ctx.signal.aborted`, so a genuine failure arriving while that signal is aborted is ignored too. omp permission denials occur before `tool_result`.
  Its exception type is lost in that event, so the extension recognizes only a single text block exactly `Operation aborted` with undefined details.
  This includes internal cancellations or timeouts that use that shape, not just user interrupts.
  A genuine failure with the identical shape is also ignored; other cancellation messages cannot be classified reliably.
  These are API/source and isolated callback checks, not authenticated model delivery verification.
  Harnesses that show a note only at another event (the `PreInvocation` of Antigravity, the `session.idle` of OpenCode) get it there, within the same turn.
  Copilot shows a note only when the hook exits 2; that is the one case the hook exits non-zero.
  Stdin that does not end within 1 second counts as no payload, and the counting gives up 1.5 seconds after the start (a session file another hook keeps locked included), logging one error line and giving no note.
  At the end of a turn in remote mode the hook then sends the spool's due entries, as `flush --hook` does: it stops sending 3.5 seconds after it starts and returns by 4.5 seconds (inside the 5-second timeout the hook is given).
  Cline's plugin allows two seconds: sending stops at one second, bookkeeping waits until 1.5 seconds, and the capture trigger has until 1.8 seconds.
  Cancelled sends remain spooled for a later retry.
  Local mode needs no flush and opens no database.
  The hook prints nothing but the note, never writes to stderr, logs any failure to `client.jsonl` and otherwise exits 0.
  `agentfeedback flush --hook`, which older installs wired, still works in remote mode; in local mode it does nothing, and the next command that runs the start-up pass delivers the spool and the inbox ([File inbox](operate.md#file-inbox)).
  Hook commands hold the binary's absolute path: the symlink it was started as, or an `agentfeedback` in any `PATH` directory, when that symlink points at the running binary (a package manager's stable link, such as Homebrew's `<prefix>/bin/agentfeedback`, which survives `brew upgrade` where the versioned target it points at does not), otherwise the resolved path.
  The path may contain only letters, digits and `/ . _ - + @ , =`, single-quoted when it holds anything outside ASCII letters, digits and `/ . _ - +`; rerun install after moving the binary.
- **Nudge settings.**
  The `[detect]` table of `config.toml`: `nudge` (default `true`; `false` keeps counting and gives no note), `same_tool` (3), `same_command` (2), `session_failures` (5), `interval_minutes` (20), `max_per_session` (3); a value of 0 or less keeps the default.
  A repository's `.agentfeedback.toml` may set `[detect] nudge = false` for work under it, and a directory whose collection is switched off gets no note either.
  A `config.toml` that cannot be read gives no note, and so does a payload without an absolute `cwd` when `[collect]` sets `disabled` or `opt_in_only`.
- **Hook state and diagnostics.**
  Counters (no command text) live in `${XDG_CACHE_HOME:-~/.cache}/agentfeedback/sessions/<harness>/<session>-<digest>.json` (the session id cut to 40 bytes, then 16 hex digits of its SHA-256), with a `.lock` file beside each, owner-only, and are deleted 7 days after their last change, as are `filed/` markers.
  Every run writes `hooks/<harness>.json` (`ts`, `event`) beside them; the Amp, Cline, OpenCode, omp and pi plugins write `hooks/<harness>.spawn-error.json` when they cannot start the binary.
  `agentfeedback doctor` prints when each harness's hook last ran and reports a spawn error newer than that.

## Install options

- **`--docs`.**
  The `agentfeedback-docs` skill goes to `<skills dir>/agentfeedback-docs/`, beside the skill's directory in [the table](#the-harness-table) (for `--mcp` too, where no skill is installed): a `SKILL.md` that maps `references/`, which holds this binary's copies of `docs/`, the OpenAPI document, `schemas/` and both install playbooks.
  A run without `--docs` removes it; an edited file in it is refused like an edited skill.
- **`--with-triage`.**
  On by default: the `agentfeedback-triage` skill goes to `<skills dir>/agentfeedback-triage/` (for `--mcp` too), this binary's copy of `skills/agentfeedback-triage/` (`SKILL.md`, `playbooks/`, `reference/`, `scripts/cluster.py`); the agent runs it only when the human invokes `/agentfeedback-triage`.
  `--with-triage=false` removes it; an edited file in it is refused like an edited skill.
  A triage directory or link install did not write (one `npx skills add` installed, say) is left as it is, with a note, and its column reads `external`; remove it and run install again to get this binary's version.
  `agentfeedback init` installs it too unless given `--no-triage` (on a terminal it asks first).
- **`--mcp`.**
  The MCP entry replaces the skill and the hook for that harness: the server's MCP instructions teach the agent, and nothing is spooled without the CLI.
  The entry is a stdio entry that runs the binary's absolute path, chosen as for hook commands: with the argument `mcp` for local (`agentfeedback mcp`, the tools on the local database), and with `mcp --server <URL>` for a server, which relays the tools to that server and never falls back to the local database.
  The key comes from `AGENT_FEEDBACK_API_KEY` or `config.toml` when the entry runs, so no key or key reference is written into a harness file; install warns when neither holds a key, and without one the entry fails to start.
  The Codex block forwards `AGENT_FEEDBACK_URL` and `AGENT_FEEDBACK_API_KEY` by name (`env_vars`).
  Rerun install after moving the binary or changing the server: the entry is replaced.
  `--with-reminder` does not apply with `--mcp` (noted when given explicitly).
- **The server.**
  `--server local|cloud|URL`, else `url` in `config.toml`, else the server the last install recorded, else a prompt on a terminal (an empty answer means local), else local: with nothing named, install wires the harnesses for local mode and records `local`.
  A `--server` that differs from `config.toml` is refused: install never changes the configured server (`doctor --init --force` does).
  Install never writes `config.toml`; when a server is named and the file does not exist, `next` holds the `doctor --init` command.

## How install edits, records and refuses

- **Edits and backups.**
  JSON and JSONC files are edited in place, keeping comments, trailing commas and formatting; nothing else in them changes.
  Before the first change to an existing file install copies it to `<file>.agentfeedback-backup`.
  Writes are atomic and stop when a file changes while install runs.
  A file with the same key twice in one object is refused (uninstall leaves it as it is and keeps its backup).
  A configuration file (JSON, JSONC or TOML) or global instruction file that is a symbolic link is edited through the link: the target is written atomically in its own directory, the link stays, and the backup sits beside the link.
  A dangling link, or one to something other than a regular file, is refused.
  Two configuration files that are the same file (one links to the other, or both link to one target) are refused.
  A linked skill (file or directory), plugin or hook file that install owns is refused: remove it and run install again; uninstall leaves such a link in place with a note.
  Uninstall restores a linked file's target from the backup through the link; a file install created that is now a link only loses the agentfeedback entries.
- **One run at a time.**
  Install, uninstall and `--dry-run` hold an exclusive lock on the home directory for the whole run, so no lock file is left behind; a second run while one holds it is refused (run it again when the first finishes).
  The lock is taken before the manifest is read.
  On a file system that cannot lock (NFS, for one) install warns on stderr and runs without it: make sure no other install runs at the same time.
  The list takes no lock.
- **The manifest.**
  `${XDG_CONFIG_HOME:-~/.config}/agentfeedback/install.json` (`0600`) records every entry, file, backup and directory install made.
  Uninstall removes exactly those: a file nobody changed since goes back to its backup byte for byte (or away, if install created it) and the backup is deleted; a changed file loses only the recorded entries and keeps its backup, listed in `backups`; an edited skill or plugin file is left in place, and so is an MCP entry whose value was changed since install (noted).
  A file someone else changed between two installs is marked diverged: uninstall never restores its backup or deletes it, but removes the recorded entries and keeps the backup, listed.
  A backup that is missing, or is not the copy install took, is not restored either; a backup equal to the file it was taken from is deleted.
  Before its first change of any kind a run writes the manifest once with its server, binary and locations; if that write fails, the run stops having changed nothing.
  After that the manifest is updated after every claude command and every file.
  Each file is checked for changes before its backup is written and again just before it is replaced; when the write fails or the file changed, the backup this run wrote for it is deleted.
  So after a failed write the manifest matches what was written, and running the command again finishes the job.
  Only a hard crash in the moment between a write and its manifest update leaves an entry unrecorded;
  the next run then refuses it as foreign, naming it, except that a leftover backup equal to its file is taken over as the backup, an empty skill directory the manifest records as created is reused, and a whole file (a skill file or plugin file) holding exactly the bytes install would write is taken over as written by install: recorded, not rewritten, no backup, and removed by uninstall.
  A skill directory the manifest records nothing of is taken over that way only when it holds nothing but such files.
  The manifest records the Codex home, Claude Code configuration directory, Gemini CLI `.gemini` directory and Copilot home of the harnesses it keeps;
  a later run under another `CODEX_HOME`, `CLAUDE_CONFIG_DIR`, `GEMINI_CLI_HOME` or `COPILOT_HOME` keeps using the recorded location for that harness, notes it, and runs `claude` with `CLAUDE_CONFIG_DIR` as recorded: set to the recorded directory when it was set at install, even to `~/.claude`, and unset when it was unset.
  Install refuses a manifest that names a path it does not write under the current environment: run it with the `HOME`, `XDG_CONFIG_HOME`, `CODEX_HOME`, `CLAUDE_CONFIG_DIR`, `GEMINI_CLI_HOME` and `COPILOT_HOME` of the install, or fix the manifest.
  Empty directories install created go, and so does the manifest when no harness is left.
  What a harness added to a file install created (OpenCode adds `$schema`) stays.
- **Foreign entries are refused.**
  An `agentfeedback` MCP entry, TOML table, `agentfeedback-docs` skill directory or plugin file with other bytes than install writes, or an identical hook, that the manifest does not record stops the run before anything is written, naming the path: remove or rename it and run install again.
  A recorded skill or plugin file edited since install is refused too, and so is an unrecorded file with other bytes in a skill directory the manifest records.
- **Skills installed another way are left.**
  An `agentfeedback` or `agentfeedback-triage` skill directory or link the manifest records nothing of (a copy or link of `skills/agentfeedback`, or one `npx skills add` installed with its `scripts/`), and that install would not take over as above, is left as it is with a note; the rest is wired, its column reads `external`, and uninstall leaves it.
  Remove it and run install again to get this binary's version.
  When the harness's plugin registry lists an `agentfeedback@<marketplace>` plugin (Claude Code: `<claude config>/plugins/installed_plugins.json`;
  Codex: a `[plugins."agentfeedback@<marketplace>"]` table in `<codex home>/config.toml` not set `enabled = false`), the plugin provides the skill: install writes none, removes the copy an earlier install wrote, wires the rule and hooks, and the skill column reads `external`.
  Install only reads those registries; one that is missing or does not parse lists no plugin.

## Harness-specific locations and notes

- **`CLAUDE_CONFIG_DIR`** moves Claude Code's settings, skills and `.claude.json` (to `$CLAUDE_CONFIG_DIR/.claude.json`), and install follows it.
  Set to `~/.claude` counts as set: Claude Code then reads `~/.claude/.claude.json`, not `~/.claude.json`.
- **Relative Claude/Codex homes.**
  Install refuses a nonempty relative `CLAUDE_CONFIG_DIR` or `CODEX_HOME` when installing that harness, including dry runs and multi-harness requests (`all` or `init` when that harness is detected).
  The whole request is refused before installation writes.
  Set an absolute path or unset the variable: resolving it against the installer's working directory could wire a different location from the harness's working directory.
  Requests for only unrelated harnesses and uninstall of recorded locations are unaffected.
- **`GEMINI_CLI_HOME`** replaces the home directory for Gemini CLI, which then keeps its skills and `GEMINI.md` in `$GEMINI_CLI_HOME/.gemini`; `install gemini-cli` follows an absolute value and ignores a relative one.
  Antigravity does not read it and keeps `~/.gemini`.
- **`COPILOT_HOME`** replaces `~/.copilot` for Copilot CLI's skills, hooks, instructions and MCP entry.
  Install follows an absolute value and ignores a relative one.
  Reinstall, check and uninstall use the recorded location even after the variable changes; manifests without a recorded Copilot location retain `~/.copilot`.
- **Claude Code's MCP entry** is checked against `.claude.json` (`~/.claude.json`, or `$CLAUDE_CONFIG_DIR/.claude.json` when the variable is set; read only): an entry removed by hand is added again by install and skipped by uninstall; one pointing at another URL, or running another command, is refused by install and left in place by uninstall.
  When `claude` is missing or `claude mcp remove` fails, uninstall goes on and notes the command to run by hand: `claude mcp remove agentfeedback --scope user`.
- **Codex** runs a new hook only after you trust it in `/hooks`.
  It passes a stdio server only the variables `env_vars` lists, so its stdio entry lists `XDG_DATA_HOME`, `XDG_CONFIG_HOME`, `XDG_CACHE_HOME` and `AGENT_FEEDBACK_URL`.
- **Cursor** also runs Claude Code's hooks and skills.

## Verification status

The [table](#the-harness-table)'s Verified column and `install --list` show how far each harness was checked: Claude Code by the live harness gate; OpenCode V1 loads the skill and connects the MCP entry; OpenCode 2 ran its plugin in a session (a failure counted, the note delivered) and reads the skill, the rule and the MCP entry;
the hook commands, the OpenCode V1 plugin and the omp extension ran outside a live session; every other harness is written from its documentation, dated in the table.
