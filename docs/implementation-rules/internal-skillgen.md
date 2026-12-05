# Implementation rules: internal/skillgen

The rules the code of `internal/skillgen` keeps that the code does not show, each with its reason.
Read the section you need before you change `internal/skillgen`; a comment in that code that holds only this file's path and an anchor cites a section here.

## Source channels

- **A fragment block `<!-- only: … -->` … `<!-- end -->` names the channels whose forms keep it: `cli` (forms that run the binary), `file` (the file inbox, for when the binary is not on `PATH`), `http` (prompt forms, for agents with nothing but HTTP), `curl`, `powershell`, `mcp` (the server's MCP instructions) and `skill` (the `skill-md` form alone).**
  `{{server}}` in a fragment is the server's base URL.
  `skillgen.go`.
- **A fragment whose heading opens inside a block lies wholly in blocks and is left out of every form that shows none of them.**
- **The forms that run the binary also show the `file` channel; the prompt forms and `mcp` never do.**
  The file inbox is local to the machine that runs the binary, while the prompt forms and `mcp` reach a server.
- **Only `skill-md` (and the plugin bundle's copy of it) shows the `skill` channel.**
  Only a copy of the skill on disk can name its own scripts, such as the Setup section's.
- **The forms that run the binary never name the server's URL (`CarriesServer`).**
  The binary's configuration carries it.
- **`NormalizeServer` admits only `urlSafe` characters in a server URL.**
  The URL is pasted into Markdown and into a double-quoted shell argument, so it may hold nothing a shell or Markdown interprets.
- **`Source` treats a parse error of the embedded source as a build defect, not a runtime condition.**
  The source is embedded, so an error means the binary was built from a broken source, and the package's tests catch it.

## Prime

- **`prime --full` (`PrimeFull`) shows the `cli` channel only, without the file inbox fallback, and stays small enough for a session-start hook; the short `Prime` names the command and the skill and stays small.**
  Running `prime` proves the binary is on `PATH`, so the fallback is never needed there.
  The instruction rules point at `prime`.

## Plugin bundle

- **The listing icon is `source/icon.png`, rendered to `.claude-plugin/icon.png`: a square PNG of 512 to 2048 px under 2 MB.**
  Claude Code's plugin validator looks for it there and accepts only that.
  The portal keeps the first icon submitted, so `source/icon.png` must be replaced before a plugin is first submitted, not after.
- **`mcpServerURL` admits `http` only for `localhost` (compared case-insensitively, no trailing dot) or a loopback address; anything else needs `https`.**
  An Agent Plugins `mcp.json` requires `https` except on the local machine, and the spec's "exactly localhost" admits no trailing dot.
- **`semver` renders the skill version as a full semantic version (`5.0` becomes `5.0.0`).**
  A plugin manifest needs a semantic version.
- **`ServerError` carries the raw URL; the CLI redacts credentials from it before showing it.**
  `plugin_test.go`.
