#!/usr/bin/env python3
"""Check that Python, shell and JavaScript programs carry no prose comments.

    python3 scripts/check-comments.py [FILE...]

The rule is docs/README.md, Writing docs, rule 15; scripts/commentcheck does
the same for Go. With no FILE, the files are every *.py, *.sh, *.js, *.mjs
and *.cjs file git tracks or would track (untracked but not ignored). Not
read: generated copies (plugins/, skills/agentfeedback-docs/), vendored
skills (.agents/), the conformance kit (conformance/) and testdata/
directories. A file that is a symbolic link is not read either.

A comment may only be:

- a shebang on the first line;
- a license line (`Copyright ...`, `SPDX-License-Identifier: ...`);
- a tool directive in its exact form, with nothing after it:
  `# shellcheck key=value ...` in shell; `# noqa`, `# type: ignore`,
  `# pragma:`, `# fmt:`, `# pylint:`, `# mypy:`, a coding line on line 1 or
  2 and a closed PEP 723 `# /// script` block in Python; `// @ts-...`,
  `// eslint-disable...` and `/* eslint ... */` in JavaScript;
- a doc pointer: the comment mark, a space, and nothing but
  docs/<path>.md#anchor or AGENT-INSTALL*.md#anchor citations separated by
  commas. scripts/check-docs.py checks that the path and the anchor exist.

In Python a module's docstring is its usage text and stays; a function's or
a class's docstring is a comment. Python comments come from the tokenizer
and docstrings from the syntax tree. Shell and JavaScript are scanned by
hand: quotes, here-documents, command substitutions, template literals and
regular expressions are followed, and a file the scanner cannot follow (a
quote, template, block comment or here-document that never closes, or a
file that does not parse as Python) is a problem, never a pass. The hand
scanners are heuristics, not parsers: the body of a here-document is data
even where the shell would expand a command in it, a `)` of a case pattern
inside `$(...)` ends the substitution early, and in JavaScript a `/` after
`)` or `}` is read as division. A case one of them reads wrongly is fixed
here and added to tests/comments/test_check_comments.py.

Problems go to stderr, one per line, and the exit status is 1.
"""

from __future__ import annotations

import ast
import bisect
import io
import os
import re
import subprocess
import sys
import tokenize
from pathlib import Path
from typing import NamedTuple

ROOT = Path(__file__).resolve().parents[1]
RULE = "docs/README.md, Writing docs, rule 15"
EXEMPT = ("plugins/", "skills/agentfeedback-docs/", ".agents/", "conformance/")
LANGS = {".py": "python", ".sh": "shell", ".js": "javascript", ".mjs": "javascript", ".cjs": "javascript"}

_ATOM = r"(?:docs/[A-Za-z0-9_./-]+|AGENT-INSTALL[A-Za-z0-9_-]*)\.md#[A-Za-z0-9_%-]+"
_LIST = rf"{_ATOM}(?:\s*,\s*{_ATOM})*"
_HASH_POINTER = re.compile(rf"#\s+{_LIST}")
_SLASH_POINTER = re.compile(rf"//\s+{_LIST}")
_HASH_LICENSE = re.compile(r"#\s*(?:Copyright\s|SPDX-License-Identifier:)")
_SLASH_LICENSE = re.compile(r"(?://|/\*)\s*(?:Copyright\s|SPDX-License-Identifier:)")
_PY_DIRECTIVE = re.compile(
    r"#\s*(?:noqa(?::\s*[A-Z0-9, ]+)?|type:\s*ignore(?:\[[\w, -]+\])?|pragma:\s*[a-z -]+|fmt:\s*(?:off|on|skip)"
    r"|pylint:\s*[\w=, -]+|mypy:\s*[\w=, -]+)")
_PY_CODING = re.compile(r"#.*?coding[:=][ \t]*[-\w.]+.*")
_PY_BLOCK_OPEN = re.compile(r"# /// [a-zA-Z0-9-]+")
_SH_DIRECTIVE = re.compile(r"#\s*shellcheck(?:\s+[a-z-]+=\S+)+")
_JS_DIRECTIVE = re.compile(
    r"//\s*@ts-(?:check|nocheck|ignore|expect-error)|//\s*eslint-(?:disable|enable)(?:-next-line|-line)?(?:\s+[\w@/, -]+)?"
    r"|/\*\s*(?:eslint(?:-disable|-enable|-env)?|globals?)\b[\w@/,:\s-]*\*/")
_HEREDOC = re.compile(r"<<(-?)[ \t]*(?:'([^']*)'|\"([^\"]*)\"|\\?([^\s;|&<>()'\"`\\]+))")
_WORD_BREAK = frozenset(" \t;()|&")
_REGEX_AFTER = frozenset("(,=:[!&|?{};+-*%<>~^")
_REGEX_WORDS = frozenset(("return", "typeof", "case", "do", "else", "in", "of", "void", "delete", "throw", "new", "yield", "await"))
_JS_LINE_END = re.compile("[\n\r  ]")

MESSAGE = ("a prose comment; a program holds only tool directives and doc pointers: move the reason to the package's file "
           "under docs/implementation-rules/ and cite the section with a comment that is only its path and anchor, "
           f"or delete the comment ({RULE})")
DOCSTRING = ("a docstring on a function or a class; only a module's docstring stays: move the reason to the package's file "
             f"under docs/implementation-rules/, or delete it ({RULE})")


class Comment(NamedTuple):
    line: int
    col: int
    end_line: int
    end_col: int
    text: str


class Found(NamedTuple):
    comments: list[Comment]
    docstrings: list[tuple[int, int]]
    errors: list[tuple[int, str]]


# docs/implementation-rules/scripts.md#check-commentspy-and-commentcheck
def scan_python(text: str) -> Found:
    found = Found([], [], [])
    try:
        for tok in tokenize.generate_tokens(io.StringIO(text).readline):
            if tok.type == tokenize.COMMENT:
                found.comments.append(Comment(tok.start[0], tok.start[1], tok.end[0], tok.end[1], tok.string))
        tree = ast.parse(text)
    except (tokenize.TokenError, SyntaxError, ValueError) as exc:
        del found.comments[:]
        found.errors.append((1, f"does not parse as Python, so its comments were not read: {exc}"))
        return found
    for node in ast.walk(tree):
        if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            continue
        first = node.body[0]
        if isinstance(first, ast.Expr) and isinstance(first.value, ast.Constant) and isinstance(first.value.value, str):
            found.docstrings.append((first.lineno, first.end_lineno or first.lineno))
    return found


# docs/implementation-rules/scripts.md#check-commentspy-and-commentcheck
def scan_shell(text: str) -> Found:
    found = Found([], [], [])
    stack: list[tuple[str, int, int]] = []
    pending: list[tuple[str, bool]] = []
    line, start = 1, 0
    i, n = 0, len(text)
    word = True

    def top() -> str:
        return stack[-1][0] if stack else "code"

    while i < n:
        ch = text[i]
        mode = top()
        if ch == "\n":
            line, start = line + 1, i + 1
            i += 1
            if mode in ("code", "$(", "`"):
                word = True
                while pending:
                    end = text.find("\n", i)
                    end = n if end == -1 else end
                    body = text[i:end]
                    if (body.lstrip("\t") if pending[0][1] else body) == pending[0][0]:
                        pending.pop(0)
                    elif end == n:
                        found.errors.append((line, f"the here-document {pending[0][0]} never closes, "
                                                   "so the lines after it were not read for comments"))
                        return found
                    line, start = line + 1, end + 1
                    i = end + 1
            continue
        if mode == "'":
            if ch == "'":
                stack.pop()
            i += 1
            continue
        if ch == "\\":
            if text[i + 1:i + 2] == "\n":
                line, start = line + 1, i + 2
            else:
                word = False
            i += 2
            continue
        if mode == "$'":
            if ch == "'":
                stack.pop()
            i += 1
            continue
        two = text[i:i + 2]
        if two == "$(":
            arith = text[i:i + 3] == "$(("
            stack.append(("((" if arith else "$(", line, 0))
            i += 3 if arith else 2
            word = True
            continue
        if two == "${":
            stack.append(("${", line, 0))
            i += 2
            continue
        if ch == "`":
            if mode == "`":
                stack.pop()
            else:
                stack.append(("`", line, 0))
            i += 1
            word = True
            continue
        if ch == '"':
            if mode == '"':
                stack.pop()
            else:
                stack.append(('"', line, 0))
            i += 1
            word = False
            continue
        if mode == '"':
            i += 1
            continue
        if mode == "${":
            if ch == "}":
                stack.pop()
            elif ch == "'":
                stack.append(("'", line, 0))
            i += 1
            word = False
            continue
        if mode == "((":
            if two == "))":
                stack.pop()
                i += 2
            else:
                i += 1
            word = False
            continue
        if ch == "'":
            stack.append(("$'" if text[i - 1:i] == "$" else "'", line, 0))
            i += 1
            word = False
            continue
        if two == "((" and word:
            stack.append(("((", line, 0))
            i += 2
            continue
        if ch == "(" and mode == "$(":
            stack[-1] = ("$(", stack[-1][1], stack[-1][2] + 1)
        elif ch == ")" and mode == "$(":
            if stack[-1][2] == 0:
                stack.pop()
                i += 1
                word = False
                continue
            stack[-1] = ("$(", stack[-1][1], stack[-1][2] - 1)
        if ch == "#" and word:
            end = text.find("\n", i)
            end = n if end == -1 else end
            found.comments.append(Comment(line, i - start, line, end - start, text[i:end]))
            i = end
            continue
        if two == "<<" and text[i + 2:i + 3] != "<" and text[i - 1:i] != "<":
            m = _HEREDOC.match(text, i)
            if m:
                tag = next(g for g in m.groups()[1:] if g is not None)
                pending.append((tag, bool(m.group(1))))
                i = m.end()
                word = False
                continue
        word = ch in _WORD_BREAK
        i += 1
    for mode, where, _ in stack:
        if mode in ("'", '"', "$'", "`"):
            found.errors.append((where, "a quote opens here and never closes, so the lines after it were not read for comments"))
            break
    if pending:
        found.errors.append((line, f"the here-document {pending[0][0]} never closes, so the lines after it were not read for comments"))
    return found


# docs/implementation-rules/scripts.md#check-commentspy-and-commentcheck
def scan_javascript(text: str) -> Found:
    found = Found([], [], [])
    starts = [0] + [m.end() for m in re.finditer("\n", text)]

    def at(i: int) -> tuple[int, int]:
        k = bisect.bisect_right(starts, i) - 1
        return k + 1, i - starts[k]

    stack: list[tuple[str, int]] = []
    last, word = "", ""
    i, n = 0, len(text)
    if text.startswith("#!"):
        i = text.find("\n")
        i = n if i == -1 else i
    while i < n:
        ch, two = text[i], text[i:i + 2]
        if stack and stack[-1][0] == "`":
            if ch == "\\":
                i += 2
            elif ch == "`":
                stack.pop()
                last, word = "x", ""
                i += 1
            elif two == "${":
                stack.append(("${", i))
                last, word = "", ""
                i += 2
            else:
                i += 1
            continue
        if two == "//":
            m = _JS_LINE_END.search(text, i)
            end = m.start() if m else n
            found.comments.append(Comment(*at(i), *at(end), text[i:end]))
            i = end
            continue
        if two == "/*":
            end = text.find("*/", i + 2)
            if end == -1:
                found.errors.append((at(i)[0], "a block comment opens here and never closes"))
                return found
            found.comments.append(Comment(*at(i), *at(end + 2), text[i:end + 2]))
            i = end + 2
            continue
        if ch in "'\"":
            j = i + 1
            while j < n and text[j] != ch and text[j] != "\n":
                j += 2 if text[j] == "\\" else 1
            if j >= n or text[j] == "\n":
                found.errors.append((at(i)[0], "a string opens here and never closes on its line"))
                return found
            i = j + 1
            last, word = "x", ""
            continue
        if ch == "`":
            stack.append(("`", i))
            i += 1
            continue
        postfix = text[i - 2:i] in ("++", "--") or text[:i].rstrip()[-2:] in ("++", "--")
        keyword = last == "w" and word in _REGEX_WORDS and text[:i].rstrip()[-len(word) - 1:-len(word)] != "."
        if ch == "/" and not postfix and (last == "" or last in _REGEX_AFTER or keyword):
            j, in_class = i + 1, False
            while j < n and text[j] != "\n" and (in_class or text[j] != "/"):
                if text[j] == "\\":
                    j += 1
                elif text[j] == "[":
                    in_class = True
                elif text[j] == "]":
                    in_class = False
                j += 1
            if j >= n or text[j] == "\n":
                found.errors.append((at(i)[0], "a regular expression opens here and never closes on its line"))
                return found
            i = j + 1
            last, word = "x", ""
            continue
        if ch == "{":
            stack.append(("{", i))
        elif ch == "}" and stack:
            stack.pop()
        if ch.isalnum() or ch in "_$":
            word = word + ch if last == "w" and i > 0 and (text[i - 1].isalnum() or text[i - 1] in "_$") else ch
            last = "w"
        elif not ch.isspace():
            last, word = ch, ""
        i += 1
    for mode, where in stack:
        if mode == "`":
            found.errors.append((at(where)[0], "a template literal opens here and never closes"))
    return found


SCANNERS = {"python": scan_python, "shell": scan_shell, "javascript": scan_javascript}


def allowed(lang: str, comments: list[Comment]) -> set[int]:
    keep: set[int] = set()
    block: list[int] = []
    for k, c in enumerate(comments):
        s = c.text.strip()
        if block:
            prev = comments[block[-1]]
            if c.col == 0 and c.line == prev.line + 1:
                block.append(k)
                if s == "# ///":
                    keep.update(block)
                    block = []
                continue
            block = []
        if c.line == 1 and c.col == 0 and s.startswith("#!"):
            keep.add(k)
        elif lang == "python":
            if c.col == 0 and _PY_BLOCK_OPEN.fullmatch(s):
                block = [k]
            elif _PY_DIRECTIVE.fullmatch(s) or _HASH_POINTER.fullmatch(s) or _HASH_LICENSE.match(s):
                keep.add(k)
            elif c.line <= 2 and c.col == 0 and _PY_CODING.fullmatch(s):
                keep.add(k)
        elif lang == "shell":
            if _SH_DIRECTIVE.fullmatch(s) or _HASH_POINTER.fullmatch(s) or _HASH_LICENSE.match(s):
                keep.add(k)
        elif _JS_DIRECTIVE.fullmatch(s) or _SLASH_POINTER.fullmatch(s) or _SLASH_LICENSE.match(s):
            keep.add(k)
    return keep


def problems(rel: str, text: str) -> list[str]:
    lang = LANGS[Path(rel).suffix]
    found = SCANNERS[lang](text)
    keep = allowed(lang, found.comments)
    out = list(found.errors)
    out += [(c.line, MESSAGE) for k, c in enumerate(found.comments) if k not in keep]
    out += [(first, DOCSTRING) for first, _ in found.docstrings]
    return [f"{rel}:{line}: {msg}" for line, msg in sorted(out)]


def in_scope(rel: str) -> bool:
    return Path(rel).suffix in LANGS and not rel.startswith(EXEMPT) and "/testdata/" not in "/" + rel


def git_files(root: Path) -> list[str]:
    out = subprocess.run(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"],
                         cwd=root, check=True, capture_output=True).stdout
    return sorted({p for p in os.fsdecode(out).split("\0")
                   if p and in_scope(p) and (root / p).is_file() and not (root / p).is_symlink()})


def run(root: Path, files: list[str]) -> tuple[list[str], str]:
    found: list[str] = []
    counts = {"python": 0, "shell": 0, "javascript": 0}
    for rel in files:
        suffix = Path(rel).suffix
        if suffix not in LANGS:
            found.append(f"{rel}: not a Python, shell or JavaScript file")
            continue
        try:
            text = (root / rel).read_bytes().decode("utf-8")
        except (UnicodeDecodeError, OSError) as exc:
            found.append(f"{rel}: cannot be read as UTF-8 text: {exc}")
            continue
        counts[LANGS[suffix]] += 1
        found += problems(rel, text)
    summary = (f"check-comments: {counts['python']} python, {counts['shell']} shell, "
               f"{counts['javascript']} javascript files, no prose comment")
    return found, summary


def main(argv: list[str]) -> int:
    found, summary = run(ROOT, argv or git_files(ROOT))
    if found:
        for p in found:
            print(p, file=sys.stderr)
        print(f"check-comments: {len(found)} problem(s)", file=sys.stderr)
        return 1
    print(summary)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
