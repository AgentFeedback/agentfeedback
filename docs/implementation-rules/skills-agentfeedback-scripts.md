# Implementation rules: skills/agentfeedback/scripts

The rules the code of `skills/agentfeedback/scripts/` keeps that the code does not show, each with its reason.
Read the section you need before you change the shipped `install.sh`; a comment in that code that holds only this file's path and an anchor cites a section here.

## install.sh

- **`install.sh` keeps a working `agentfeedback` (its `version` exits 0 within 10 seconds) found on `PATH` or in `~/.local/bin`, passes over one on `PATH` that does not run, and stops on a non-running file in `~/.local/bin` rather than overwrite it.**
- **The existing binary's `version` runs without `AGENT_FEEDBACK_API_KEY` in its environment.**
  The run only decides whether to keep the binary and must not hand it the key.
- **Only tags of the form `scripts/release.sh` accepts are installed: `vX.Y.Z` or `vX.Y.Z-rc.N` with no leading zeros.**
  A branch, a commit or a bare number is refused.
  Without `--version` or `AGENT_FEEDBACK_VERSION` it installs the latest stable release; a pre-release is installed only when named.
- **`AGENT_FEEDBACK_RELEASE_URL` accepts `file://` only, with the layout `<root>/download/<tag>/<asset>` and `<root>/latest/download/<asset>`.**
  No other source replaces GitHub Releases.
- **Exit codes: `0` installed or already present, `1` failed with nothing installed, `2` refused (bad arguments, version or source); the binary's path is the last line of stdout.**
- **`curl` runs with `-q` first.**
  A `~/.curlrc` must not change where or how the download happens.
- **Checksum lines are parsed in both `<hash>  <name>` and `<hash> *<name>` forms.**
- **On macOS, an `amd64` architecture is replaced by `arm64` when `sysctl hw.optional.arm64` reports Apple silicon.**
  A shell translated by Rosetta reports `x86_64` on Apple silicon.
- **The binary is staged in a fresh directory beside the target and renamed into place.**
  The rename is atomic, the staged file keeps its name (Windows runs only `*.exe`), and the binary runs there rather than in a temporary directory that may be mounted `noexec`.
