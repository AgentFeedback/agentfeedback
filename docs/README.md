# AgentFeedback docs: index and writing rules

Every doc of this repository with when to read it, the rules the docs are written by, and where a new doc goes.
Read it when you look for a doc, and before you write or change one.
`just docs-check` enforces the rules marked *checked*; the others are the author's and the reviewer's part.

## The docs

| Doc | Read when |
|---|---|
| [`AGENT-INSTALL.md`](../AGENT-INSTALL.md) | You are an agent asked to install the client and wire it into a harness |
| [`AGENT-INSTALL-STACK.md`](../AGENT-INSTALL-STACK.md) | You are an agent asked to install the server and the client on one machine |
| [operate.md](operate.md) | You run AgentFeedback: local mode, a server, configuration, backup, restore, upgrade, uninstall |
| [harnesses.md](harnesses.md) | You wire a coding-agent harness, check or remove its wiring, or need what install writes and why it refused |
| [issues.md](issues.md) | You rank or remediate the canonical issues of a hosted server with `agentfeedback issues` |
| [sessions.md](sessions.md) | You turn past coding-agent sessions into feedback: the commands, states and formats |
| [session-stores.md](session-stores.md) | A harness's sessions are missing or misread, or you change a session reader |
| [api.md](api.md) | You call the HTTP API of a server, or change its narrative |
| [openapi.yaml](openapi.yaml) | You need the contract itself: every route, parameter and body |
| [recipes/http-curl.md](recipes/http-curl.md), [recipes/http-powershell.md](recipes/http-powershell.md) | You file a report over HTTP from a shell, without the binary; generated, never edited by hand |
| [security.md](security.md) | You assess the trust boundary, or change what the client collects, reads or writes |
| [develop.md](develop.md) | You change the service, the client, a skill or a gate: layout, commands, the rules the code does not show, verification |
| [releases.md](releases.md) | You cut, verify or recover a release, or need the notes of a version |
| [integrations/clawhub.md](integrations/clawhub.md), [integrations/hermes.md](integrations/hermes.md), [integrations/nanoclaw.md](integrations/nanoclaw.md) | You submit AgentFeedback to that platform's catalog |
| `docs/implementation-rules/README.md` | You change a package or a script: its rules that the code does not show, each with its reason, one file per package |
| `README.md` | You meet the project: what it is, how to start, where to get it, the integrations |
| `AGENTS.md` | You are an agent about to change this repository; it is the only instruction file |
| `conformance/README.md` | You implement or change what a server does with bodies, identity, exports and imports |
| `scripts/npm/README.md` | You change the page the npm package shows |

The skills (`skills/`, their sources in `internal/skillgen/source/`) are prompts shipped into harnesses, not docs: the rules below do not bind them, and their own gates are in [develop.md](develop.md#verification-before-you-are-done).
`skills/agentfeedback-docs/references/` is a generated copy of the docs; `.ignore` keeps it and `plugins/` out of a default `rg` search, and naming the path searches them.

## Writing docs

The rules bind the docs listed above.
Their numbers are stable: a gate message and a review cite "rule 6".

1. **An agent is the first reader.**
   A reader who has seen only this index can tell from a doc's first lines whether to read on, and can act on one section without reading the rest.
   - *Why:* an agent pays for every line a search returns and every file it opens, trusts what it reads, and remembers nothing between sessions.
   - *Checked:* no; it is the question a reviewer asks.
2. **Disclose progressively.**
   `AGENTS.md` routes to this index and to a doc, a doc to its sections; each layer says when to read the next and never repeats it.
   - *Why:* the top layers are read most often, so they are the smallest; a copy drifts.
   - *Checked:* in part, by rule 5.
3. **Every doc opens the same way** (*checked*: the title, and that a paragraph is there): a level-1 title on the first line, then, before the first level-2 heading, a paragraph that says what the doc covers and when to read it.
   Lead with the command where there is one.
   What the paragraph says is the author's part.
   - *Why:* a uniform opening makes "should I read this?" a ten-line read.
4. **Every doc is current.**
   There is no status line and no archive: material that stopped being true is deleted, and git keeps it.
   - *Why:* a superseded text next to the live one is acted on.
   - *Checked:* no.
5. **Links resolve and every doc is reachable from this index** (*checked*, anchors included).
   The route tables of `README.md` and `AGENTS.md` name every `.md` file under `docs/` too, the generated recipes included.
   A row of this index that names a file that is gone fails the gate.
   In this index a doc that is not copied into the docs skill (one outside `docs/` and the install playbooks, or under `docs/implementation-rules/`) is named by its path in a code span, which the gate reads as a link, because the index is copied into that skill and a link out of the copied set would not resolve there.
   A directory under `docs/` with its own `README.md` is named in the route tables by that file alone, and that file links to every doc beside it.
   - *Why:* an unreachable doc does not exist for an agent that starts here; a broken anchor sends it to the top of a long file.
6. **Every read is small** (*checked*: the caps, and that a long doc has a contents table with a row for every section).
   - **One sentence per line, at most 400 characters.**
     A renderer joins the lines of a paragraph, so the page reads the same.
     A sentence over the cap breaks after a clause and continues on the next line.
   - **A table row is at most 1,200 characters.**
     A table whose cells hold paragraphs is a list.
     The caps count every character of the line as it is in the file, markup, link targets and HTML comments included.
   - **Fenced blocks are exempt**, and hold commands, output or a layout, never paragraphs.
   - **A doc over 60,000 bytes opens with a contents table** before its first level-2 heading: one linked row per section, with when to read it.
     The gate checks that every level-2 section has a row; that a row says the right thing is the author's part.
   - *Why:* a search returns the sentence that matched, a diff shows the sentence that changed, and no file needs loading whole.
   - *Note:* the gate cannot tell one sentence from two; "one sentence per line" is the author's part, the cap is the gate's.
7. **Sections stand alone, and are cited by path and anchor** (*checked*: every `docs/<path>.md#<anchor>` and install-playbook citation in a file resolves, from code, scripts and error messages too).
   A heading says what its section holds, and there is no "as above".
   Renaming a cited heading, or moving a doc, repoints every citation in the same commit.
   - *Why:* released binaries, catalog listings and `llms.txt` cite these paths and anchors, so a doc moves only for a strong reason.
   - *Note:* the gate reads the files git tracks or would track, and leaves out four kinds.
     A test's strings may name a doc that does not exist, so in a test only a pointer comment is read; fixtures under `testdata/` are not read.
     Generated and vendored files are changed at their source.
     The conformance data is a contract of its own, though `conformance/README.md` is read.
     The per-version notes of [releases.md](releases.md) describe the tree at their tag.
8. **One home per fact.**
   Link to it; never restate it.
   A generated file is changed at its source.
   - *Why:* the second copy is the one that goes stale, and a reader cannot tell which one it is reading.
   - *Checked:* no; the render gates of [develop.md](develop.md#verification-before-you-are-done) cover the generated copies.
9. **Evidence.**
   `[unverified]` marks what was not checked.
   A date appears only on a fact read outside this repository that can change without a commit here, such as the day a harness's documentation was read.
   - *Why:* an unmarked sentence is taken as verified, and a date on an inside fact is history.
   - *Checked:* no.
10. **Plain markdown that survives a text read.**
    Tables for facts that share attributes, fenced blocks for commands and output; no fact lives only in a picture.
    - *Why:* agents read the source, not the render.
    - *Checked:* no.
11. **Fix docs in place.**
    A doc that was wrong, stale or missing something the task needed is fixed in the same commit as the work.
    - *Why:* the agent that hit the gap is the only one who knows it exists.
    - *Checked:* no.
12. **Built and planned.**
    A doc states what is built in the present tense, with no marker; `[planned]` marks what is designed and not built, and the commit that builds it removes the marker.
    A doc carries no progress: no "in part", no order of tasks, no owner, no delivery date.
    - *Why:* progress changes daily and belongs to the tracker.
    - *Checked:* no.
13. **No history** (*checked*: no ticket key in any file git tracks or would track, the release notes included; the delivery skill under `.agents/skills/deliver-ticket/`, whose examples show a key, is not read).
    A doc says what is true now; git says what changed, when and why.
    No account of a former state, no changelog prose, no ticket key: a key belongs in a branch name and a commit subject.
    Which release a statement holds from is a fact about the present and stays.
    The per-version notes of [releases.md](releases.md) and the "Changes" section of [api.md](api.md#changes) are what the project publishes about its past, and are exempt.
    - *Why:* history in a doc is a second, worse copy of `git log`, and it buries the present under its own past.
14. **Nothing machine-, user- or organization-specific.**
    A doc names no host, account or private path of whoever wrote it.
    - *Why:* the docs ship in the binary and are read on every machine.
    - *Checked:* no.
15. **No prose comments in code** (*checked* by `just comment-check`).
    A program file holds code, the lines a tool reads, and doc pointers: a comment that is nothing but the comment mark, a space, and the path of a doc with an anchor, such as `// docs/implementation-rules/internal-store.md#binding-json`.
    `just docs-check` resolves every pointer, in tests too.
    What the code does goes into names, types and tests; why it must be so goes into the package's file under `docs/implementation-rules/`, and the code site that must keep the rule cites the section.
    - **Programs** are Go (tests included), Python, shell and JavaScript.
      In Python a module's docstring is the script's usage text and stays; a function's or a class's docstring is a comment.
    - **Lines a tool reads** stay, in their exact form with no prose after them: a shebang, a license line, `//go:` and `//nolint` directives, a `// Output:` block of a Go example, a cgo preamble, `# shellcheck`, `# noqa`, a PEP 723 script block.
      A script's usage text is what its `--help` prints, never a header comment.
    - **The Go and Python checks use the languages' own parsers; the shell and JavaScript checks are hand scanners**, whose known limits are in the usage text of `scripts/check-comments.py`.
    - **Not read:** configuration (YAML, TOML, the justfile, Dockerfiles, Nix, ignore files), fixtures under `testdata/`, the conformance kit, generated and vendored files.
      Program text held in a string, such as the plugin files `internal/harness` writes into a harness, is data: its comments are for whoever opens that file, far from this repository.
    - *Why:* a comment is a second home for a fact that no gate reads, so it goes stale beside the code that changed; a reason in a doc is found by a search, read in one section, and checked by rule 7 when it is cited.

When a gate reads a doc or a program wrongly, the gate is wrong: fix it (`scripts/check-docs.py`, `scripts/check-comments.py`, `scripts/commentcheck/`) and add the case to its tests; never change correct content to pass.

### Style

- **The answer first**, then the reason, then the detail.
- **Present tense, active voice, the actor named.**
- **A rule with its reason** in the same sentence or the next.
- **One term per thing**, the one the code uses.
- **A trap is a standing rule**, not a story.
- **Bold for the phrase a skimming reader must not miss**; backticks for anything that can be typed or searched.

## Where new docs go

| You are writing | It goes |
|---|---|
| How to run, configure, back up or migrate | A section of [operate.md](operate.md) |
| How to wire a harness | A section of [harnesses.md](harnesses.md) |
| How a harness stores its sessions, or what its reader reads | The harness's section of [session-stores.md](session-stores.md) |
| What a route does, with an example | [openapi.yaml](openapi.yaml) first, then [api.md](api.md); the six-artifact rule of [develop.md](develop.md#rules-that-are-not-visible-in-the-code) |
| A rule the code must keep that the code does not show | The package's file under `docs/implementation-rules/`; a rule that spans packages, in [develop.md](develop.md#rules-that-are-not-visible-in-the-code) |
| What the client collects, reads or writes | [security.md](security.md) |
| What changed in a release | The version's notes in [releases.md](releases.md) |
| How to submit to a new catalog | A new file under `docs/integrations/`, with a row here and in both route tables |
| A new topic that fits none of these | A new file under `docs/`, with a row here and in both route tables, added to `llms.txt` when agents outside the repository need it |
| A plan, a task list, progress, a measurement's raw output | No doc: the tracker and the commit message hold them; the result goes into the doc that relies on it |
