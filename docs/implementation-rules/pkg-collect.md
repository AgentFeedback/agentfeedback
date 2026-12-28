# Implementation rules: pkg/collect

The rules the code of `pkg/collect` keeps that the code does not show, each with its reason.
Read the section you need before you change `pkg/collect`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Bounded, regular-file reads

- **`pkg/collect` opens no network connection, enumerates no processes and reads nothing under `/proc` or `/sys`.**
- **Every metadata read is bounded and refuses anything but a regular file (`readMeta`), so a FIFO or device never blocks collection; `.agentfeedback.toml` is additionally refused when it is a symlink.**
  `readLooseObject` inflates only a bounded prefix of a loose object, because only tag headers are ever parsed.
- **`validRefName` accepts only `HEAD` or a relative slash-separated name under `refs/` with no empty, `.` or `..` component, no backslash and no NUL.**
  Ref names read from repository files become paths under the git directory, so an unchecked name could escape it.

## Running git safely

- **`gitSource.run` drops every `GIT_*` variable of the process and runs `git -c core.fsmonitor=false` with fixed variables.**
  No inherited variable can point git at another repository, config or trace file, and the fixed ones keep git from taking locks, prompting or translating its output.
- **`git status` (`git_dirty`) runs only when the parsed local config has no `filter.*` key and no `include` or `includeIf`, and is known to have been read whole (`statusSafe`).**
  `git status` can run programs named by repository config (`core.fsmonitor` and the clean/process filters `.gitattributes` assigns), and a repository unpacked from an archive brings its own `.git/config`.
  `parseConfig` does not follow includes, so an include could add a filter it cannot see.
- **Each git command is bounded by `DefaultGitTimeout` (2 s) unless `Options.GitTimeout` is set; after one timeout git is not asked again during that collection and every remaining key comes from the files (`fallbackSource`).**
  After a timeout kill the wait for git's output pipes is bounded by `gitWaitDelay`, in case a child of git still holds them.
- **When git refuses the repository (a `safe.directory` refusal) or sees a different repository than the walk found, every key comes from `fileSource` (`probe`).**
- **`gitSource` asks for full ref names and strips the prefixes itself.**
  `--short` would turn a branch that shares its name with a tag into `heads/<name>`.

## git and the file parser agree

- **`gitSource` and `fileSource` must give the same values for every key except `git_dirty`, which needs git.**
- **Without git, an annotated tag whose ref is loose (so packed-refs has no peeled line) and whose tag object is only in a pack is not reported as `git_tag`; git sees it.**

## Harness detection

- **`harnesses` is an ordered allow-list: the first harness with a non-empty marker wins, and inner harnesses are listed before `claude-code`.**
  Nested launches carry the outer harness's markers too.
  The omp shell exports both `OMPCODE` and `CLAUDECODE`, so its exact `OMPCODE` marker takes precedence over Claude Code's marker and the collector skips Claude Code's session variables.
  A Codex worker can inherit both shell markers, so either of its markers takes precedence over them.
  Codex sets `CODEX_SANDBOX` only in its macOS sandbox, but sets `CODEX_THREAD_ID` for commands even without a sandbox.
  The thread id matches the id in `sessions list` for a rollout named by thread alone, including a subagent's own thread.
  For [compound rollout names](internal-sessions.md#codex-rollouts), the listing includes the rollout suffix and `CODEX_THREAD_ID` does not.
  On any platform, Claude Code or omp started inside Codex can look like Codex started inside either one, so Codex wins over `CLAUDECODE` and `OMPCODE` in both directions.
  Use `--harness` on `submit` to name the actual harness.
  OpenCode 2 sets `OPENCODE_SESSION_ID` beside the `OPENCODE` both versions set, so `opencode-v2` comes before `opencode-v1`.
  `PI_MODEL` and `OPENCODE_MODEL` are legacy wrapper variables and are checked last.
- **A harness's own variables are read only when that harness is the detected one, and no variable prefix is ever sniffed.**
  Shell profiles export keys such as `OPENCODE_API_KEY` everywhere.
- **Omit `context.agent` when `AI_AGENT` identifies a known harness different from the one the report carries, including an explicit harness override.**
  A worker can inherit its parent's agent name.
  An agent identifies a harness by its exact name or by that name followed by an underscore, so a custom value such as `pipeline-bot` stays intact.
  Keep the value when the report has no harness.
- **`AGENT_FEEDBACK_SESSION_ID` is applied last to the session id so callers can override the detected value.**

## Home path and remotes

- **`folder` is `~` when the working directory is the home directory, because the home directory's basename is the username.**
- **A local remote (an absolute path or a `file://` URL) is reported relative to home exactly as `repo_root` is (`localRemote`).**
- **`ScrubRemote` cuts the userinfo of a `scheme://` URL through the last `@` of the authority (the text up to the first `/` after `://`) before removing the query and fragment.**
  A `#` or `?` inside a password then cannot hide the credentials from the cut.

## Narrowing rules

- **The opt-in test (`resolvedWithin`) resolves symlinks in the checked directory and compares case exactly, unlike the deny test.**
  A symlink into an allowed directory must not carry an outside directory in.
- **Callers that select by directory use `Within` so they match exactly as `[collect]` does.**
- **`tildePath` slices the home prefix off rather than calling `filepath.Rel`.**
  `within` guarantees the prefix, and slicing keeps a case-folded match intact where `filepath.Rel` would not.
- **For `Check`, an unreadable, unparseable or symlinked `.agentfeedback.toml` is a warning and no narrowing; any key outside `repoFileKeys` is ignored with a warning.**
- **`RepositorySettings` exposes only recognised policy values, never arbitrary repository content.**
- **The deny test (`withinAny`) matches when any form of the path, as written or with symlinks resolved, lies within any form of the denied directory, folding case where the filesystem usually does (`foldCase`).**
  Any way of reaching a denied directory counts.
