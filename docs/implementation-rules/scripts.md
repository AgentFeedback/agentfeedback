# Implementation rules: scripts

The rules the code of `scripts/` keeps that the code does not show, each with its reason.
Read the section you need before you change a script under `scripts/`; a comment in that code that holds only this file's path and an anchor cites a section here.

## deploy.sh

- **`scripts/deploy.sh` generates the remote `API_KEY` once, preserves an existing remote `.env`, and never prints the key.**
  A rerun pins `AGENTFEEDBACK_IMAGE` to the requested tag in that `.env` without rotating the key.
  `DEPLOY_REMOTE`, `DEPLOY_IMAGE` and `DEPLOY_DIR` may live in the gitignored `.private/deploy.env`.
  The host must be able to pull the image: a public package or a logged-in Docker.

## e2e.sh

- **Every request `scripts/e2e.sh` makes to an operation of `openapi.yaml` goes through `req <operationId>`; an `openapi.yaml` operation neither exercised nor listed in `PENDING` fails the run as `UNCOVERED`, and an exercised one still listed in `PENDING` fails as `STALE`.**
  `req` runs inside `$(...)` subshells, so it records coverage to a file (`COVFILE`) rather than a shell variable.
  The probe of a route that does not exist has no operation and calls `curl` directly, as do the blocks run from the curl recipe.
- **`scripts/e2e.sh` uses unique keys and content on every run.**
  It writes rows (submissions, a tombstone, processing marks) into whatever service it targets, so uniqueness is what keeps it safe to rerun against a persistent database.
- **The curl recipe blocks run with the URL and key placeholders turned into variable references set only in each block's environment.**
  Neither the URL nor the key is pasted into the source text.
  These calls bypass `req`; their operations must be covered elsewhere in the suite.
- **`curl --head` writes the headers to `-o` as well, so the export body size comes from `-w`, not from the output file.**

## gate.sh

- **Every step runs as its own `bash scripts/gate.sh` process, never as a function called from a condition.**
  Bash ignores `set -e` inside a function called from an `if`, so such a step would pass whenever its last command passes.
- **The runner names the step for that process in `AF_GATE_STEP`, never in an argument.**
  An argument would let `just ci` reach one step without the toolchain check, the tree comparison and the summary.
  The step process unsets the variable before it runs the step, so the self-test's nested runner starts as a runner.
- **The `skills` step runs `just build` first.**
  `tests/skill/triage-playbooks.py` needs `bin/agentfeedback`, and a step run by name must not test a stale binary.
- **A step that leaves out a check reports it through `skip`, and so does a step whose tests skip themselves without `node` or `npm`.**
  The check then shows on the step's `PASS` line and in the summary of a passing or a failing run, not only in a log nobody opens after a pass.
  The runner cannot see a test skip itself, so a test that starts to depend on another optional tool gets its `skip` line in the step that runs it.
- **A step that runs several commands runs each through `run`.**
  The log then holds each command line, and a failure prints the last one as `failed in:`, because the tail of a log does not always show which command ended it.
- **`toolchain` and `gate` always run first and `tree` always last, whatever steps are named.**
  A result from the wrong toolchain or a broken runner proves nothing, and any step can change the tree.
- **The runner stops at the first failing step.**
  Format, build, renders and tests depend on each other, so later steps only add noise; a step is rerun alone by name.
- **The summary is the last line, and the `ci` recipe carries `[no-exit-message]`.**
  `just` then prints nothing after it, so the last line alone states the result.
  A run that fails before its first step, on a tree `git` cannot snapshot, ends on a summary line too.
- **The runner refuses a step table in which a step has no function or no hint, before anything runs.**
  The self-test compares the real table's step names with its own list, so a step dropped from the table or a renamed function fails the gate's own test and not a later reader.
- **The logs live under `bin/`.**
  Git ignores that directory, so the logs are not part of the tree snapshot.
- **The tree snapshot covers untracked files with their content and skips a nested repository.**
  Git lists a nested repository, such as a linked worktree under the checkout, as a directory, which has no content to hash.
- **On a failure the runner prints the lines that match Go's failure markers before the tail of the log.**
  `go test ./...` prints a failing test long before its last 40 lines.
- **`AF_GATE_LOGS` and `AF_GATE_TABLE` exist for the self-test, `tests/gate/test_gate.sh`, which also runs the runner through `just ci`.**
  They give it a log directory and a step table of its own.
- **When `AF_GATE_TABLE` is set, every summary line starts with `just ci (test table):`.**
  A stray variable can then never produce the real gate's summary.

## gate-e2e.sh

- **`scripts/gate-e2e.sh` fails with one line when another listener holds `E2E_ADDR`.**
  Another process on that address would answer the suite instead of the fresh server and produce dozens of misleading failed checks.

## gate-local.sh

- **`scripts/gate-local.sh` checks file modes only where `stat` speaks GNU.**
  macOS `stat` has no `-c`.

## gate-nix.sh

- **`scripts/gate-nix.sh` mounts the repository and both git directories read-only at their absolute host paths.**
  A linked worktree resolves its Git metadata through absolute paths, so the mounts must preserve them.

## in-container.sh

- **`scripts/in-container.sh` runs the command as the caller's uid:gid in the current directory.**
  Rewrites a gate makes (`just check`, `just skills`) then land owned by the caller.
- **The git directories, including a linked worktree's that live outside the repository, are mounted read-only.**
- **The justfile's `GOFLAGS` (`-mod=readonly`) is passed into the container.**
  Commands that bypass `just`, such as the `go build` in `live-harness.sh`, must still ignore a stray `vendor/`.

## live-harness.sh

- **`scripts/live-harness.sh` mounts nothing of the repository but the built binary and `tests/live/`, with no network and a tmpfs `HOME`, and times out after `AF_LIVE_TIMEOUT` seconds (default `600`).**

## release.sh

- **The Nix package's explicit version equals the immutable release tag.**
  Nix source builds cannot recover a Git tag from GitHub's source archive.
- **`scripts/release.sh` checks that Docker holds a working login for `ghcr.io` before anything becomes public.**
  GoReleaser pushes the image after the tag is public; the check reuses stored credentials and never prompts.
  Write access to the package is not checkable without a push.
- **An unreachable `origin` fails the preflight explicitly.**
  Otherwise it would read as "no such tag".
- **The gh token's write access is checked before anything becomes public.**
  The tag is pushed over git and the release over the gh token, so a git push succeeding proves nothing about the token.
- **The Go toolchain used is `go.mod`'s `toolchain` line, whatever `go` is on `PATH`, and the tag is named to GoReleaser explicitly.**
  Naming the tag stops GoReleaser from selecting another tag on `HEAD`.
- **The gates run in the script itself, on the exact commit that is tagged.**
  There is no hosted CI for the merge and release gates.
- **Release runs must stay serialized.**
  The shared `dist` tree is not safe for concurrent runs.
- **The live Homebrew tap is re-read after the long build gates, immediately before publishing.**
- **The snapshot images and the smoke container are removed on every exit path, including from the `EXIT` traps (`remove_smoke`).**
- **`origin` must be the repository `$repo` names.**
  Tags go to `origin` and the release to `$repo` (and `.goreleaser.yaml`'s `release.github`), so they must be the same repository.
- **`check_sums` checks the `install.sh` line of `SHA256SUMS` against the committed `$install_sh`.**
  GoReleaser lists `install.sh` from the tree; a build directory holds no copy of it.

## check-homebrew.py

- **`scripts/check-homebrew.py` matches the generated nested `on_macos`/`on_linux` and `on_arm`/`on_intel` selectors, not merely four URLs.**
  A valid checksum in the wrong architecture branch still installs the wrong binary.
- **A release build templates the download tag as `v#{version}`; a snapshot, whose version is not the tag's, keeps the literal tag.**
  `tests/packaging/test_homebrew.py` relies on the same GoReleaser behaviour.

## contract-check.py

- **`schemas/checkup-report.v1.json` and `schemas/integrations.v1.json` are exempt from the `openapi.yaml` reference check (`REPOSITORY_DATA_SCHEMAS`).**
  They describe repository or local data, not the API.
- **The plugin schema is validated in `scripts/contract-check.py`, not in Go.**
  Its name pattern uses a lookahead, which Go's `regexp` does not support.
- **A backtick fence whose info string contains a backtick is not a fence (`_fence_open`).**
  This follows CommonMark and matches `scripts/check-docs.py`.

## package-release.py

- **`verified_archives` opens no archive until every one of the six archives matches `SHA256SUMS`.**
  Other distribution formats reuse those bytes and rely on them being verified.
- **`archive_binary` reads the single regular root binary without extracting archive paths.**
- **A ZIP entry without Unix file type bits is accepted as a regular file.**
  DOS ZIP files commonly omit those bits.
- **Every binary is validated before any output package is written.**
- **The macOS wheel tags advertise macOS 13 as the minimum and nothing older.**
  Go 1.27 requires macOS 13.

## playbooks.py

- **`vscode` is the one install harness that takes only the MCP entry; client step 2.3 wires the skill for every other install harness (`SKILL_HARNESSES`).**
- **The human's answers are validated against the form the playbook asks for (`answers`).**
  They become shell text in the commands.
- **The stack key goes from the stack's key file to the command's stdin without passing through the gate's process.**
  It stands in for the human typing the key.
- **A command that fails before reading its stdin leaves `cat` on a broken pipe; the command's own exit code is then the failure to report, not `cat`'s.**
- **Verify conditions read stdout only.**
  `docker exec` does not keep the order of lines across stdout and stderr.
- **A `degraded` system state in the playbook container is accepted.**
  Units a container cannot start fail; the user manager does not.
- **A local release is built in the toolchain container into its own directory under the repository's `dist/`, and staged readable by the container's users whatever the host's umask.**
  `dist/` is the place the container can write.
- **The staged `SHA256SUMS` lists the archives and `install.sh` sorted by name, as GoReleaser writes it, and the staged `install.sh` is the committed one.**
- **Client step 2.1 runs `install.sh` only after its `SHA256SUMS` line is checked.**
- **Client step 2.2 establishes the remote config that `init`, `doctor` and the wiring report use; the public endpoint probes do not depend on it.**
- **In the stack playbook, the client joins the server at the URL step S5 set, as another machine would.**
- **Every client step number `AGENT-INSTALL-STACK.md` cites, fenced blocks included, is a step of `AGENT-INSTALL.md`.**
  The stack playbook runs the client's steps by number, so a renumbered or removed client step would send the agent to a wrong step or to none.
  A citation stands on one line, in any letter case: `client step` with a number, which only `or` and `(or` continue, or `client steps` with a number, which `,`, `and` and `or` continue.
  A comma or an `and` ends the singular form, so "client step 2.1, 30 seconds later" cites step 2.1 alone; a number written another way is not read.
- **Step S4's Verify loop also waits out the server restart before expecting `401`.**

## pypi/launcher.py

- **On Windows, the PyPI launcher ignores `KeyboardInterrupt` while it waits and lets the native child own shutdown.**
  Console Ctrl-C reaches the child too.

## publish-npm.py

- **`scripts/publish-npm.py` publishes the launcher package `cli` only after every `cli-*` platform package.**
  The launcher depends on exact-version platform packages, which must exist when it is published.

## check-docs.py

- **`_read` reads bytes and decodes them; no line end is translated.**
  A problem's line number is then the line in the file, and the cap of a line in a CRLF file is counted without its `\r`.
- **A symbolic link, a non-regular file and a file that is not UTF-8 text are never read.**
  The link check reports such a Markdown file as a problem once; the rule checks skip it, so one bad file gives one message.
- **Structure comes from the code-stripped lines, heading text from the raw line.**
  A `#` inside a fence opens no heading, while a code span in a heading keeps its content in the anchor, as GitHub renders it.
  The section check and the anchor collector ask the raw line for a setext underline too, because a list item that holds only a code span strips to a lone dash.
- **A reference definition is not a reachability edge.**
  Nothing shows whether a definition is used, so a doc that only a definition names is not reached from the index.
- **A table is a run of lines that start with `|` and holds a delimiter row.**
  A single line that starts with a pipe is prose and takes the line cap, and a link on it is no contents table.
- **The size limits and the contents table read `docs/releases.md` up to its first version heading, the line where the pointer check stops.**
  One function finds that line on the code-stripped lines, so a version heading shown inside a fenced block ends nothing; the line caps still read the whole file.
- **Every `raw.githubusercontent.com` URL of a `main` branch in `llms.txt` names a file of the tree.**
  Agents outside the repository fetch these URLs, so a moved doc would leave them a dead one that no relative link check sees.
  The pattern takes any owner and repository name, so a renamed repository does not turn the check off.
- **The pointer check reads the delivery sidecar, `.agents/skills/deliver-ticket/deliver-ticket.yaml`, and no other file under `.agents/skills/` (`PROJECT_OWNED`).**
  The sidecar is maintained in this repository and cites its docs, so a renamed heading must fail there too; the files around it are vendored and are changed at their source.

## check-comments.py and commentcheck

- **A file a scanner cannot follow is a problem, never a pass.**
  After a quote, a template literal, a block comment or a here-document that never closes, every later comment would go unseen, so the gate fails at the line where it opens; a Python or Go file that does not parse fails the same way.
- **Go is read with `go/parser`, Python with `tokenize` and `ast`; shell and JavaScript are scanned by hand.**
  The gate's toolchain holds no parser for the last two, which is why their scanners fail closed and their cases live in `tests/comments/test_check_comments.py`.
- **The Go checker lets an empty `//` line stand.**
  `gofmt` writes one between a pointer comment and a `//go:` directive and puts it back when it is removed.
- **A Go file is generated only when its `// Code generated ... DO NOT EDIT.` line stands before the package clause.**
  The same words lower in a file are prose, as the Go tools read them.
- **`// Output:` stays only as the last comment group of an `Example` function in a `_test.go` file, and a comment stays above `import "C"`.**
  `go test` compares the first with what the example prints, and cgo compiles the second.
- **A directive is matched whole, and a pointer needs a space after the comment mark and an anchor.**
  A prefix match lets prose ride behind `# noqa` or `//nolint`, and a pointer written `//docs/...` is one `check-docs.py` does not resolve.
- **A comment above `import "C"` stays only when that import stands alone.**
  cgo compiles the comment of a single `import "C"` declaration and ignores the one above an import group.
- **The shell and JavaScript scanners are heuristics with stated limits.**
  The usage text of `check-comments.py` lists them; a case one reads wrongly is fixed there with its test, never worked around in the script it misread.
- **Neither checker removes anything.**
  A removal is proven first that it changed no code (the token stream for Go, the syntax tree for Python, the printed program for shell, the minified output for JavaScript), and that proof is run by hand with the commit that needs it.
