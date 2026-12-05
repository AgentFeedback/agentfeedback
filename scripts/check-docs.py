#!/usr/bin/env python3
"""Check the Markdown files: links, route tables and the writing rules.

    python3 scripts/check-docs.py

The files are every *.md file git tracks or would track (untracked but not
ignored). YAML front matter, fenced code blocks, inline code spans and HTML
comments (outside fences and code spans) are not read.

1. Every relative link target resolves: inline links and images, reference
   definitions and HTML href/src attributes. The path is URL-decoded and
   resolved against the linking file's directory (a leading / is the
   repository root); it must exist and stay inside the repository. Targets
   with a URL scheme (http:, https:, mailto:, ...) or a leading // are not
   checked.
2. Every fragment on a link to a Markdown file (a bare #fragment is the same
   file) names a heading slug, by GitHub's rules, or an explicit id/name
   attribute in that file. Fragments are compared lowercased. Fragments on
   other targets (docs/openapi.yaml#...) are not checked.
3. The route table under "## Start here" in README.md and the one under
   "## Route by task" in AGENTS.md each name every document: every .md file
   under docs/, docs/openapi.yaml, AGENT-INSTALL.md, AGENT-INSTALL-STACK.md
   and llms.txt (those that exist).

A Markdown file that is a symbolic link, or is not UTF-8 text, is a problem.

The writing rules are those of docs/README.md. "The docs" below are README.md,
AGENTS.md, AGENT-INSTALL*.md, conformance/README.md, scripts/npm/README.md and
every .md file under docs/ except the generated docs/recipes/.

4. Shape (rule 6): outside fenced blocks and front matter no line of a doc
   is longer than 400 characters and no table row longer than 1200. A table
   is a run of lines that start with | and holds a delimiter row. The whole
   line counts, code spans, link targets and HTML comments included, without
   its line end. A doc over 60000 bytes has level-2 sections and, before the
   first, a table with a row that links to each of them.
5. Opening (rule 3): a doc's first line is a level-1 title, and a line of
   prose (not a heading, table row, list item, quote, HTML or reference
   definition) precedes its first level-2 heading.
6. Reachability (rule 5): every doc is reached from docs/README.md by
   inline links and HTML href/src attributes between docs. In the index
   itself a code span that holds a doc's repository path counts as a link,
   because the index is copied into the docs skill, where a link out of the
   copied set would not resolve; an index code span that holds the path of
   a .md file that does not exist is a problem.
7. Ticket keys (rule 13): no file git tracks or would track holds a tracker
   key (AFOSS-n, AFDEV-n, AF-n). Not read: the delivery skill, whose
   examples show one, and files that are symbolic links or not UTF-8 text.
8. Doc pointers (rule 7): a docs/<path>.md or AGENT-INSTALL*.md path
   written anywhere in such a file, bare or after ./, ../ or $VAR/, names an
   existing file, and a #fragment after it names one of its headings. Not
   read: generated and vendored files, tests and their fixtures (a test may
   name a doc that does not exist), the conformance data (its README is
   read), and docs/releases.md from its first version heading on (a
   version's notes describe the tree at its tag).

Problems go to stderr, one per line, and the exit status is 1.
"""

from __future__ import annotations

import os
import re
import subprocess
import sys
import unicodedata
from pathlib import Path
from urllib.parse import unquote

ROOT = Path(__file__).resolve().parents[1]

ROUTE_TABLES = (("README.md", "Start here"), ("AGENTS.md", "Route by task"))
REQUIRED_FIXED = ("docs/openapi.yaml", "AGENT-INSTALL.md", "AGENT-INSTALL-STACK.md", "llms.txt")

LINE_CAP = 400
ROW_CAP = 1200
CONTENTS_FROM = 60000
INDEX = "docs/README.md"
RULES = "docs/README.md, Writing docs"

GENERATED = ("skills/agentfeedback-docs/", "plugins/", "docs/recipes/", "skills/agentfeedback/SKILL.md")
VENDORED = (".agents/skills/",)
TICKET = re.compile(r"(?<![A-Za-z0-9_])(?:AFOSS|AFDEV|AF)-[0-9]+(?![A-Za-z0-9_])")
TICKET_EXEMPT = (".agents/skills/deliver-ticket/",)
POINTER = re.compile(r"(?<![\w.*-])((?:docs/[\w./-]+|AGENT-INSTALL[\w-]*)\.md)(?!\w)(?:#([^\s`\"'()\[\]<>,;]*))?")
POINTER_PREFIX = re.compile(r"(?:\./|(?:\.\./)+|\$\{?[A-Za-z_]\w*\}?/)?")
POINTER_EXEMPT = GENERATED + VENDORED + ("tests/",)
RELEASE_NOTES = ("docs/releases.md", re.compile(r"## v[0-9]"))

_FENCE = re.compile(r"^[ \t]*(`{3,}|~{3,})(.*)$")
_CODE_SPAN = re.compile(r"(`+)(.+?)(?<!`)\1(?!`)")
_REF_DEF = re.compile(r"^ {0,3}\[([^\]]+)\]:[ \t]*(<[^>]*>|\S+)")
_HTML_ATTR = re.compile(r"""\b(?:href|src)\s*=\s*(?:"([^"]*)"|'([^']*)')""", re.I)
_ID_ATTR = re.compile(r"""\b(?:id|name)\s*=\s*(?:"([^"]*)"|'([^']*)')""", re.I)
_ATX = re.compile(r"^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$")
_DELIMITER = re.compile(r"^[ \t]*\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$")
_SETEXT = re.compile(r"^ {0,3}(=+|-+)[ \t]*$")
_SCHEME = re.compile(r"^[a-zA-Z][a-zA-Z0-9+.-]*:")


def git_files(root: Path, *pathspec: str) -> list[str]:
    out = subprocess.run(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", *pathspec],
                         cwd=root, check=True, capture_output=True).stdout
    return sorted({p for p in os.fsdecode(out).split("\0") if p and (root / p).exists()})


def _front_matter_end(lines: list[str]) -> int:
    """Index of the line closing YAML front matter, or -1 when there is none."""
    if not lines or lines[0].rstrip() != "---":
        return -1
    for j in range(1, len(lines)):
        if lines[j].rstrip() in ("---", "..."):
            return j
    return -1


def _strip_line(line: str, in_comment: bool, spans: list[str] | None = None) -> tuple[str, bool]:
    """One line outside fences with inline code spans and HTML comments
    blanked, whichever starts first winning; returns the comment state.
    The content of each code span outside a comment is appended to spans."""
    out: list[str] = []
    i = 0
    while i < len(line):
        if in_comment:
            end = line.find("-->", i)
            if end == -1:
                out.append(" " * (len(line) - i))
                break
            out.append(" " * (end + 3 - i))
            i = end + 3
            in_comment = False
            continue
        c = line.find("<!--", i)
        m = _CODE_SPAN.search(line, i)
        if m and (c == -1 or m.start() < c):
            out.append(line[i:m.start()])
            out.append(" " * len(m.group(0)))
            if spans is not None:
                spans.append(m.group(2))
            i = m.end()
            continue
        if c == -1:
            out.append(line[i:])
            break
        out.append(line[i:c] + "    ")
        i = c + 4
        in_comment = True
    return "".join(out), in_comment


def scan(text: str) -> tuple[list[str], list[bool], list[tuple[int, str]]]:
    """The file's lines with YAML front matter, fenced blocks, HTML comments
    and inline code blanked out (line numbers are preserved); for each line
    whether it is front matter or part of a fenced block; and (1-based line,
    content) of every code span outside those and outside comments.
    Comments are only recognised outside fences and code spans."""
    lines = text.split("\n")
    out: list[str] = []
    code: list[bool] = []
    spans: list[tuple[int, str]] = []
    fm = _front_matter_end(lines)
    fence: str | None = None
    in_comment = False
    for idx, line in enumerate(lines):
        if idx <= fm:
            out.append("")
            code.append(True)
            continue
        m = _FENCE.match(line)
        if fence is None:
            if not in_comment and m and not (m.group(1)[0] == "`" and "`" in m.group(2)):
                fence = m.group(1)
                out.append("")
                code.append(True)
                continue
            found: list[str] = []
            stripped, in_comment = _strip_line(line, in_comment, found)
            out.append(stripped)
            code.append(False)
            spans += [(idx + 1, f) for f in found]
        else:
            if m and m.group(1)[0] == fence[0] and len(m.group(1)) >= len(fence) and not m.group(2).strip():
                fence = None
            out.append("")
            code.append(True)
    return out, code, spans


def strip_code(text: str) -> list[str]:
    """The first value of scan: the code-stripped lines."""
    return scan(text)[0]


def _inline_targets(line: str) -> list[str]:
    """Targets of [text](target) and ![alt](target) on one line."""
    targets = []
    i = line.find("](")
    while i != -1:
        j = i + 2
        while j < len(line) and line[j] in " \t":
            j += 1
        if j < len(line) and line[j] == "<":
            end = line.find(">", j)
            if end != -1:
                targets.append(line[j + 1:end])
        else:
            depth, k = 0, j
            while k < len(line):
                ch = line[k]
                if ch == "(":
                    depth += 1
                elif ch == ")":
                    if depth == 0:
                        break
                    depth -= 1
                elif ch in " \t":
                    break
                k += 1
            if k > j:
                targets.append(line[j:k])
        i = line.find("](", i + 2)
    return targets


def links(lines: list[str]) -> list[tuple[int, str]]:
    """(1-based line, target) for every link in code-stripped lines."""
    found = []
    for n, line in enumerate(lines, 1):
        for t in _inline_targets(line):
            found.append((n, t))
        m = _REF_DEF.match(line)
        if m:
            t = m.group(2)
            found.append((n, t[1:-1] if t.startswith("<") else t))
        for m in _HTML_ATTR.finditer(line):
            found.append((n, m.group(1) if m.group(1) is not None else m.group(2)))
    return found


def _strip_inline(text: str) -> str:
    """Heading text as GitHub renders it, before slugging."""
    parts = re.split(r"(`+[^`]*?`+)", text)
    out = []
    for p in parts:
        if p.startswith("`"):
            out.append(p.strip("`"))
            continue
        p = re.sub(r"!\[([^\]]*)\]\([^)]*\)", r"\1", p)
        p = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", p)
        p = re.sub(r"\[([^\]]*)\]\[[^\]]*\]", r"\1", p)
        p = re.sub(r"<[^>]+>", "", p)
        p = p.replace("*", "")
        p = re.sub(r"(?<![^\W_])_+|_+(?![^\W_])", "", p)
        out.append(p)
    return "".join(out)


def slug(text: str) -> str:
    """GitHub's heading anchor, without the duplicate suffix."""
    text = _strip_inline(text).strip().lower()
    kept = "".join(c for c in text if c in " -" or unicodedata.category(c)[0] in "LMN" or unicodedata.category(c) == "Pc")
    return kept.replace(" ", "-")


def headings(raw_lines: list[str], lines: list[str]) -> list[str]:
    """Heading texts in document order, from code-stripped lines (raw lines
    give the text, so code spans in a heading keep their content)."""
    found = []
    for i, line in enumerate(lines):
        m = _ATX.match(line)
        if m:
            found.append((m.group(2) or "", i))
            continue
        if i > 0 and _SETEXT.match(line) and lines[i - 1].strip() and not _ATX.match(lines[i - 1]) \
                and not lines[i - 1].lstrip().startswith(("|", "- ", "* ", "+ ", ">")):
            found.append((lines[i - 1].strip(), i - 1))
    out = []
    for text, i in found:
        m = _ATX.match(raw_lines[i])
        out.append((m.group(2) or "") if m else raw_lines[i].strip())
    return out


def anchors(text: str) -> set[str]:
    """Every fragment a link may name in this Markdown text, lowercased."""
    raw = text.split("\n")
    lines = strip_code(text)
    result: set[str] = set()
    slugs: set[str] = set()
    for h in headings(raw, lines):
        base = s = slug(h)
        n = 0
        while s in slugs:
            n += 1
            s = f"{base}-{n}"
        slugs.add(s)
        result.add(s)
    for line in lines:
        for m in _ID_ATTR.finditer(line):
            result.add((m.group(1) if m.group(1) is not None else m.group(2)).lower())
    return result


def _resolve(root: Path, src: str, path: str) -> str | None:
    """The target path relative to root, or None when it leaves the repository."""
    base = "" if path.startswith("/") else os.path.dirname(src)
    rel = os.path.normpath(os.path.join(base, path.lstrip("/")))
    if rel == ".":
        return ""
    if os.path.isabs(rel) or Path(rel).parts[0] == "..":
        return None
    return rel


def route_table(lines: list[str], heading: str) -> list[str] | None:
    """The table rows under '## heading' (code-stripped lines), or None."""
    start = None
    for i, line in enumerate(lines):
        if line.strip() == f"## {heading}":
            start = i + 1
            break
    if start is None:
        return None
    rows: list[str] = []
    for line in lines[start:]:
        if _ATX.match(line):
            break
        if line.lstrip().startswith("|"):
            rows.append(line)
        elif rows:
            break
    return rows or None


def required_docs(root: Path, all_files: list[str]) -> list[str]:
    req = [f for f in all_files if f.startswith("docs/") and f.endswith(".md")]
    req += [f for f in REQUIRED_FIXED if (root / f).exists()]
    return sorted(set(req))


def check(root: Path, md_files: list[str], all_files: list[str]) -> tuple[list[str], int]:
    problems: list[str] = []
    cache: dict[str, set[str]] = {}

    def anchors_of(rel: str) -> set[str]:
        if rel not in cache:
            cache[rel] = anchors(_read(root, rel) or "")
        return cache[rel]

    count = 0
    for src in md_files:
        text = _read(root, src)
        if text is None:
            problems.append(f"{src}: not a readable UTF-8 text file")
            continue
        lines = strip_code(text)
        for n, target in links(lines):
            target = target.strip()
            if not target or target.startswith("//") or _SCHEME.match(target):
                continue
            count += 1
            path, _, frag = target.partition("#")
            path = path.split("?", 1)[0]
            if path:
                rel = _resolve(root, src, unquote(path))
                if rel is None or not (root / rel).exists():
                    problems.append(f"{src}:{n}: broken link {target}")
                    continue
            else:
                rel = src
            if frag and rel.endswith(".md") and (root / rel).is_file():
                if unquote(frag).lower() not in anchors_of(rel):
                    problems.append(f"{src}:{n}: broken anchor {target}")

    required = required_docs(root, all_files)
    for rel_file, heading in ROUTE_TABLES:
        if not (root / rel_file).exists():
            problems.append(f"{rel_file}: missing (it carries the route table \"{heading}\")")
            continue
        rows = route_table(strip_code(_read(root, rel_file) or ""), heading)
        if rows is None:
            problems.append(f"{rel_file}: no route table under \"## {heading}\"")
            continue
        named = set()
        for _, target in links(rows):
            path = target.partition("#")[0].split("?", 1)[0]
            if not path or path.startswith("//") or _SCHEME.match(path):
                continue
            rel = _resolve(root, rel_file, unquote(path))
            if rel is not None:
                named.add(rel)
        for doc in required:
            if doc not in named:
                problems.append(f"{rel_file}: route table \"{heading}\" does not name {doc}")
    return problems, count


def is_doc(rel: str) -> bool:
    """Whether the writing rules apply to this Markdown file."""
    if rel in ("README.md", "AGENTS.md", "conformance/README.md", "scripts/npm/README.md"):
        return True
    if re.fullmatch(r"AGENT-INSTALL[^/]*\.md", rel):
        return True
    return rel.startswith("docs/") and rel.endswith(".md") and not rel.startswith(GENERATED)


def _read(root: Path, rel: str) -> str | None:
    """The file's text; None when it is a symbolic link, not a regular file,
    not UTF-8 or unreadable. Line ends are kept as they are on disk."""
    p = root / rel
    try:
        if p.is_symlink() or not p.is_file():
            return None
        return p.read_bytes().decode("utf-8")
    except (UnicodeDecodeError, OSError):
        return None


def _sections(raw: list[str], stripped: list[str], code: list[bool]) -> list[tuple[int, str]]:
    """(line index, title) of every level-2 heading, ATX or setext."""
    out = []
    for i, line in enumerate(stripped):
        if code[i]:
            continue
        m = _ATX.match(line)
        if m and len(m.group(1)) == 2:
            out.append((i, (_ATX.match(raw[i]) or m).group(2) or ""))
        elif i > 0 and re.match(r"^ {0,3}-+[ \t]*$", line) and not code[i - 1] and stripped[i - 1].strip() \
                and not _ATX.match(stripped[i - 1]) and not stripped[i - 1].lstrip().startswith(("|", "- ", "* ", "+ ", ">")):
            out.append((i - 1, raw[i - 1].strip()))
    return out


def _table_rows(raw: list[str], code: list[bool]) -> set[int]:
    """Indexes of the lines that belong to a table: a run of lines that
    start with | and holds a delimiter row."""
    rows: set[int] = set()
    i = 0
    while i < len(raw):
        if code[i] or not raw[i].lstrip().startswith("|"):
            i += 1
            continue
        j = i
        while j < len(raw) and not code[j] and raw[j].lstrip().startswith("|"):
            j += 1
        if any(_DELIMITER.match(raw[k]) for k in range(i, j)):
            rows.update(range(i, j))
        i = j
    return rows


def check_shape(rel: str, text: str) -> list[str]:
    problems = []
    raw = [line.rstrip("\r") for line in text.split("\n")]
    stripped, code, _ = scan(text)
    rows = _table_rows(raw, code)
    for i, line in enumerate(raw):
        if code[i]:
            continue
        if i in rows:
            if len(line) > ROW_CAP:
                problems.append(f"{rel}:{i + 1}: a table row of {len(line)} characters; the cap is {ROW_CAP}: "
                                f"shorten its cells, or turn the table into a list ({RULES}, rule 6)")
        elif len(line) > LINE_CAP:
            problems.append(f"{rel}:{i + 1}: a line of {len(line)} characters; the cap is {LINE_CAP}: one sentence per line, "
                            f"a longer sentence broken after a clause ({RULES}, rule 6)")
    size = len(text.encode("utf-8"))
    if size <= CONTENTS_FROM:
        return problems
    found = _sections(raw, stripped, code)
    sections = [slug(title) for _, title in found]
    first = found[0][0] if found else len(raw)
    if not sections:
        problems.append(f"{rel}: {size} bytes and no level-2 section; over {CONTENTS_FROM} bytes a doc is cut into sections "
                        f"and opens with a contents table ({RULES}, rule 6)")
        return problems
    linked = set()
    for i in rows:
        if i < first:
            linked.update(unquote(t[1:]).lower() for t in _inline_targets(stripped[i]) if t.startswith("#"))
    if not linked:
        problems.append(f"{rel}: {size} bytes and no contents table before the first level-2 heading; over {CONTENTS_FROM} "
                        f"a doc opens with a table of one linked row per section and when to read it ({RULES}, rule 6)")
        return problems
    for name in sections:
        if name not in linked:
            problems.append(f"{rel}: the contents table has no row that links to #{name}; "
                            f"give every level-2 section a row ({RULES}, rule 6)")
    return problems


def check_opening(rel: str, text: str) -> list[str]:
    raw = text.split("\n")
    stripped, code, _ = scan(text)
    if code[0] or not re.match(r"#[ \t]+\S", raw[0]):
        return [f"{rel}: the first line is not a level-1 title ({RULES}, rule 3)"]
    found = _sections(raw, stripped, code)
    for i in range(1, found[0][0] if found else len(raw)):
        s = stripped[i].strip()
        if code[i] or not s or not re.search(r"[^\W\d_]", s):
            continue
        if s.startswith(("#", "|", "<", ">")) or re.match(r"(?:[-*+]|\d+[.)])(?:\s|$)", s) or _REF_DEF.match(raw[i]):
            continue
        return []
    return [f"{rel}: no paragraph before the first level-2 heading; say what the doc covers and when to read it "
            f"({RULES}, rule 3)"]


def doc_edges(root: Path, src: str, text: str, docs: set[str]) -> set[str]:
    """The docs this doc links to, by inline links and HTML attributes; a
    reference definition is not an edge, since nothing shows whether it is
    used. In the index a code span holding a doc's path counts."""
    out = set()
    stripped, _, spans = scan(text)
    targets = [t for line in stripped for t in _inline_targets(line)]
    targets += [m.group(1) if m.group(1) is not None else m.group(2) for line in stripped for m in _HTML_ATTR.finditer(line)]
    for target in targets:
        path = target.strip().partition("#")[0].split("?", 1)[0]
        if not path or path.startswith("//") or _SCHEME.match(path):
            continue
        rel = _resolve(root, src, unquote(path))
        if rel is None:
            continue
        if rel not in docs and (rel + "/README.md").lstrip("/") in docs:
            rel = (rel + "/README.md").lstrip("/")
        if rel in docs:
            out.add(rel)
    if src == INDEX:
        out.update(span.strip() for _, span in spans if span.strip() in docs)
    return out


def check_reachability(root: Path, texts: dict[str, str]) -> list[str]:
    docs = set(texts)
    if INDEX not in docs:
        return [f"{INDEX}: missing (it is the docs index) ({RULES}, rule 5)"]
    problems = []
    for n, span in scan(texts[INDEX])[2]:
        name = span.strip()
        if re.fullmatch(r"[\w./-]+\.md", name) and not (root / name).is_file():
            problems.append(f"{INDEX}:{n}: names {name}, which does not exist; remove the row or name the doc that replaced it "
                            f"({RULES}, rule 5)")
    seen, todo = {INDEX}, [INDEX]
    while todo:
        src = todo.pop()
        for rel in doc_edges(root, src, texts[src], docs) - seen:
            seen.add(rel)
            todo.append(rel)
    return problems + [f"{rel}: not reachable from {INDEX}; give it a row in the index, or link it from a doc the index lists "
                       f"({RULES}, rule 5)" for rel in sorted(docs - seen)]


def check_tickets(root: Path, all_files: list[str]) -> list[str]:
    problems = []
    for rel in all_files:
        if rel.startswith(TICKET_EXEMPT):
            continue
        text = _read(root, rel)
        if text is None:
            continue
        for n, line in enumerate(text.split("\n"), 1):
            m = TICKET.search(line)
            if m:
                problems.append(f"{rel}:{n}: the ticket key {m.group(0)}; a key belongs in a branch name and a commit subject: "
                                f"remove it and keep the sentence ({RULES}, rule 13)")
    return problems


def _pointer_exempt(rel: str) -> bool:
    if rel.startswith(POINTER_EXEMPT) or "/testdata/" in "/" + rel or rel.endswith("_test.go"):
        return True
    return rel.startswith("conformance/") and rel != "conformance/README.md"


def check_pointers(root: Path, all_files: list[str]) -> tuple[list[str], int]:
    problems: list[str] = []
    cache: dict[str, set[str] | None] = {}
    count = 0
    for rel in all_files:
        if _pointer_exempt(rel):
            continue
        text = _read(root, rel)
        if text is None:
            continue
        lines = text.split("\n")
        probe = strip_code(text) if rel == RELEASE_NOTES[0] else lines
        for n, line in enumerate(lines, 1):
            if rel == RELEASE_NOTES[0] and RELEASE_NOTES[1].match(probe[n - 1]):
                break
            for m in POINTER.finditer(line):
                before = re.search(r"[^\s`\"'()\[\]<>,;=]*$", line[:m.start()]).group(0)
                if not POINTER_PREFIX.fullmatch(before):
                    continue
                path, frag = m.group(1), m.group(2)
                count += 1
                if not (root / path).is_file():
                    problems.append(f"{rel}:{n}: cites {path}, which does not exist; name the doc that holds it now "
                                    f"({RULES}, rule 7)")
                    continue
                frag = unquote(frag or "").rstrip(".:").lower()
                if not frag:
                    continue
                if path not in cache:
                    target = _read(root, path)
                    cache[path] = None if target is None else anchors(target)
                if cache[path] is None:
                    problems.append(f"{rel}:{n}: cites {path}#{frag}, but {path} is not a readable UTF-8 text file")
                elif frag not in cache[path]:
                    problems.append(f"{rel}:{n}: cites {path}#{frag}, which is not a heading of that file; a renamed heading "
                                    f"is repointed in the same commit ({RULES}, rule 7)")
    return problems, count


def check_rules(root: Path, md_files: list[str], all_files: list[str]) -> tuple[list[str], int, int]:
    """Checks 4 to 8; returns the problems, the number of docs and of doc pointers."""
    problems: list[str] = []
    texts: dict[str, str] = {}
    for rel in md_files:
        if not is_doc(rel):
            continue
        text = _read(root, rel)
        if text is None:
            continue
        texts[rel] = text
        problems += check_shape(rel, text)
        problems += check_opening(rel, text)
    problems += check_reachability(root, texts)
    problems += check_tickets(root, all_files)
    pointer_problems, pointers = check_pointers(root, all_files)
    return problems + pointer_problems, len(texts), pointers


def run(root: Path) -> tuple[list[str], str]:
    """Every check on the repository at root: the problems and the summary line."""
    md_files = git_files(root, "*.md")
    all_files = git_files(root)
    problems, count = check(root, md_files, all_files)
    rule_problems, docs, pointers = check_rules(root, md_files, all_files)
    summary = (f"check-docs: {len(md_files)} files, {count} links, route tables complete, "
               f"{docs} docs within the writing rules, {pointers} doc pointers resolve")
    return problems + rule_problems, summary


def main() -> int:
    problems, summary = run(ROOT)
    if problems:
        for p in problems:
            print(p, file=sys.stderr)
        print(f"check-docs: {len(problems)} problem(s)", file=sys.stderr)
        return 1
    print(summary)
    return 0


if __name__ == "__main__":
    sys.exit(main())
