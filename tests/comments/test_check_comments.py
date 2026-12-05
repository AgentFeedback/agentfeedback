#!/usr/bin/env python3
"""Tests for scripts/check-comments.py: the Python, shell and JavaScript
scanners, the comments that may stay, and the files in scope.

Usage: python3 tests/comments/test_check_comments.py
"""

import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("check_comments", ROOT / "scripts/check-comments.py")
cc = importlib.util.module_from_spec(spec)
sys.modules["check_comments"] = cc
spec.loader.exec_module(cc)

POINTER = "docs/implementation-rules/scripts.md#e2esh"


def lines(rel: str, text: str) -> list[int]:
    return [int(p.split(":")[1]) for p in cc.problems(rel, text)]


class PythonTest(unittest.TestCase):
    def test_comment_and_trailing_comment(self):
        self.assertEqual(lines("a.py", "x = 1\n# why\ny = 2  # because\n"), [2, 3])

    def test_hash_in_strings_is_no_comment(self):
        self.assertEqual(lines("a.py", 'x = "# not"\ny = """\n# not\n"""\nz = f"{x}#"\n'), [])

    def test_shebang_only_on_line_one(self):
        self.assertEqual(lines("a.py", "#!/usr/bin/env python3\nx = 1\n"), [])
        self.assertEqual(lines("a.py", "x = 1\n#!/usr/bin/env python3\n"), [2])

    def test_directives(self):
        text = "# -*- coding: utf-8 -*-\nimport os  # noqa: F401\nx = 1  # type: ignore[assignment]\ny = 2  # pragma: no cover\n# fmt: off\n"
        self.assertEqual(lines("a.py", text), [])
        self.assertEqual(lines("a.py", "#!/usr/bin/env python3\n# coding=latin-1\nx = 1\n"), [])

    def test_prose_cannot_ride_on_a_directive(self):
        text = "x = 1  # noqa because I say so\ny = 2  # type: ignore the rest\n# fmt: off for a while\nz = 3\n# coding: utf-8\n"
        self.assertEqual(lines("a.py", text), [1, 2, 3, 5])

    def test_license_line(self):
        self.assertEqual(lines("a.py", "# Copyright 2026 Someone\n# SPDX-License-Identifier: MIT\nx = 1\n"), [])

    def test_script_block(self):
        text = "#!/usr/bin/env -S uv run --script\n# /// script\n# requires-python = \">=3.12\"\n# dependencies = [\"x\"]\n# ///\n# prose\nx = 1\n"
        self.assertEqual(lines("a.py", text), [6])

    def test_script_block_that_never_closes_is_prose(self):
        self.assertEqual(lines("a.py", "# /// script\n# dependencies = []\nx = 1\n# why\n"), [1, 2, 4])
        self.assertEqual(lines("a.py", "# /// script\n# a = 1\n\n# ///\n# why\n"), [1, 2, 4, 5])

    def test_indented_script_marker_is_prose(self):
        self.assertEqual(lines("a.py", "if True:\n    # /// script\n    x = 1\n"), [2])

    def test_pointer(self):
        self.assertEqual(lines("a.py", f"# {POINTER}\nx = 1\n# docs/api.md#create, AGENT-INSTALL.md#step-1\n"), [])
        self.assertEqual(lines("a.py", f"# see {POINTER}\n# {POINTER} for why\n"), [1, 2])

    def test_pointer_needs_an_anchor_and_a_space(self):
        self.assertEqual(lines("a.py", f"# docs/api.md\n#{POINTER}\n"), [1, 2])
        self.assertEqual(lines("a.js", f"// docs/api.md\n//{POINTER}\n"), [1, 2])

    def test_module_docstring_stays(self):
        self.assertEqual(lines("a.py", '"""Usage: a.py FILE"""\nx = 1\n'), [])

    def test_function_and_class_docstrings(self):
        text = 'def f():\n    """Why."""\n    return 1\n\n\nclass C:\n    """What."""\n\n    async def g(self):\n        """How."""\n'
        problems = cc.problems("a.py", text)
        self.assertEqual([int(p.split(":")[1]) for p in problems], [2, 7, 10])
        self.assertIn("a docstring on a function or a class", problems[0])
        self.assertIn("rule 15", problems[0])

    def test_string_statement_that_is_no_docstring(self):
        self.assertEqual(lines("a.py", 'def f():\n    x = 1\n    """not first"""\n    return x\n'), [])

    def test_syntax_error_is_a_problem(self):
        problems = cc.problems("a.py", "def f(:\n    # c\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("does not parse as Python", problems[0])


class ShellTest(unittest.TestCase):
    def test_comment_forms(self):
        self.assertEqual(lines("a.sh", "#!/bin/sh\n# why\necho a # trailing\nx=1;# tight\n"), [2, 3, 4])

    def test_hash_that_is_no_comment(self):
        text = "#!/bin/sh\necho a#b \"# q\" '# s' ${#x} $# ${x#y} ${x##*/}\necho \"$((1 + 2))\" \\# escaped\n"
        self.assertEqual(lines("a.sh", text), [])

    def test_heredoc_body_is_not_read(self):
        text = "#!/bin/sh\ncat <<EOF\n# not a comment\nEOF\ncat <<-'END'\n\t# nor this\n\tEND\n# prose\n"
        self.assertEqual(lines("a.sh", text), [8])

    def test_two_heredocs_on_one_line(self):
        text = "#!/bin/sh\ncat <<A <<B\n# in a\nA\n# in b\nB\n# prose\n"
        self.assertEqual(lines("a.sh", text), [7])

    def test_here_string_is_no_heredoc(self):
        self.assertEqual(lines("a.sh", "#!/bin/sh\ngrep x <<<\"$y\"\n# prose\n"), [3])

    def test_multi_line_quote_is_not_read(self):
        self.assertEqual(lines("a.sh", "#!/bin/sh\nx='one\n# inside\ntwo' # after\n"), [4])
        self.assertEqual(lines("a.sh", "#!/bin/sh\nawk '\n# awk comment\n{ print }\n' f\n"), [])

    def test_directive_and_pointer(self):
        text = f"#!/usr/bin/env bash\n# shellcheck disable=SC2086\n# {POINTER}\n# shellcheck\n# shellcheck disable=SC2016 # why\n"
        self.assertEqual(lines("a.sh", text), [4, 5])

    def test_comment_inside_a_quoted_command_substitution(self):
        text = '#!/bin/sh\nx="$(\n  # inside\n  echo "a # not" # trailing\n)"\ny="a $(echo b) # not"\nz=`echo c # tick\n`\n'
        self.assertEqual(lines("a.sh", text), [3, 4, 7])

    def test_shift_and_quoted_text_are_no_heredoc(self):
        text = "#!/bin/bash\nx=$((1 << 2))\n(( y = 1 << EOF ))\necho \"<<EOF\" '<<EOF'\n# prose\n"
        self.assertEqual(lines("a.sh", text), [5])

    def test_heredoc_delimiter_forms(self):
        text = "#!/bin/sh\ncat <<\\END\n# a\nEND\ncat << \"E O F\"\n# b\nE O F\ncat <<EOF-1\n# c\nEOF-1\n# prose\n"
        self.assertEqual(lines("a.sh", text), [11])

    def test_escaped_and_continued_hash(self):
        self.assertEqual(lines("a.sh", "#!/bin/sh\necho a\\ #b\necho a\\\n#b\necho c \\\n  # d\n"), [6])

    def test_arithmetic_base_is_no_comment(self):
        self.assertEqual(lines("a.sh", "#!/bin/bash\nx=$(( 16#ff + ${#y} ))\n(( z = 2#101 ))\n"), [])

    def test_unclosed_quote_and_heredoc_are_problems(self):
        problems = cc.problems("a.sh", "#!/bin/sh\necho 'open\n# c\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("a.sh:2: a quote opens here and never closes", problems[0])
        problems = cc.problems("a.sh", "#!/bin/sh\ncat <<EOF\n# c\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("the here-document EOF never closes", problems[0])


class JavaScriptTest(unittest.TestCase):
    def test_comment_forms(self):
        self.assertEqual(lines("a.js", "// why\nlet x = 1; // trailing\n/* block\n   two */\nlet y = /* in */ 2;\n"), [1, 2, 3, 5])

    def test_strings_templates_and_regexes(self):
        text = ("let a = '// not', b = \"/* not */\";\nlet c = `// not ${a /* yes */} // not`;\n"
                "let d = /\\/\\/ not/.test(a), e = a / 2; // yes\nlet f = /[/]\\// ;\nreturn /x\\//.test(a);\n")
        self.assertEqual(lines("a.js", text), [2, 3])

    def test_division_after_a_postfix_operator(self):
        self.assertEqual(lines("a.js", "let x = i++ / 2; // one\nlet y = j-- /2; // two\nlet z = a.return / 2; // three\n"), [1, 2, 3])

    def test_hashbang_and_line_separator(self):
        self.assertEqual(lines("a.mjs", "#!/usr/bin/env node\nlet x = 1; // one\u2028let y = '//';\n"), [2])

    def test_interpolation_starts_fresh(self):
        self.assertEqual(lines("a.js", "let x = a`${/\\/\\//.test(b)}`; // one\n"), [1])

    def test_prose_cannot_ride_on_a_directive(self):
        self.assertEqual(lines("a.js", "// @ts-ignore because\n// eslint-disable-next-line no-console -- why not\n// @ts-nocheck\n"), [1])

    def test_division_after_a_value_is_no_regex(self):
        self.assertEqual(lines("a.mjs", "let x = a / b; // one\nlet y = (a) / 2; // two\nlet z = a[0] / 2 / 3; // three\n"), [1, 2, 3])

    def test_nested_template(self):
        self.assertEqual(lines("a.cjs", "let x = `a ${b ? `c ${d} // not` : {}} // not`;\n// yes\n"), [2])

    def test_directives_and_pointer(self):
        text = f"#!/usr/bin/env node\n// @ts-check\n// eslint-disable-next-line no-console\n/* eslint-env node */\n// {POINTER}\n"
        self.assertEqual(lines("a.js", text), [])

    def test_unclosed_forms_are_problems(self):
        for text, want in (("/* open\n", "a block comment opens here"), ("let x = 'open\n", "a string opens here"),
                           ("let x = `open\n", "a template literal opens here")):
            problems = cc.problems("a.js", text)
            self.assertEqual(len(problems), 1, text)
            self.assertIn(want, problems[0])


class ScopeTest(unittest.TestCase):
    def test_in_scope(self):
        for rel in ("scripts/a.py", "skills/agentfeedback/scripts/install.sh", "internal/ui/static/app.js", "tests/x.mjs",
                    "scripts/npm/launcher.cjs"):
            self.assertTrue(cc.in_scope(rel), rel)

    def test_out_of_scope(self):
        for rel in ("plugins/x/install.sh", "skills/agentfeedback-docs/a.py", ".agents/skills/x/a.sh", "conformance/ref.py",
                    "pkg/x/testdata/a.js", "a.go", "justfile", "a.yaml"):
            self.assertFalse(cc.in_scope(rel), rel)

    def test_run_reports_unreadable_and_foreign_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "bad.py").write_bytes(b"x = '\xff'\n")
            (root / "ok.sh").write_text("#!/bin/sh\necho a\n", encoding="utf-8")
            found, summary = cc.run(root, ["bad.py", "ok.sh", "a.go", "gone.py"])
            self.assertEqual(len(found), 3)
            self.assertIn("bad.py: cannot be read as UTF-8 text", found[0])
            self.assertIn("a.go: not a Python, shell or JavaScript file", found[1])
            self.assertEqual(summary, "check-comments: 0 python, 1 shell, 0 javascript files, no prose comment")


if __name__ == "__main__":
    unittest.main()
