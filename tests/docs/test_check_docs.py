#!/usr/bin/env python3
"""Tests for scripts/check-docs.py: slugs, code skipping, link and anchor
resolution, the route tables, and the writing rules (shape, opening,
reachability, ticket keys, doc pointers, the files llms.txt lists). Fixture repositories are temporary
directories; only the last test runs git, on this repository.

Usage: python3 tests/docs/test_check_docs.py
"""

import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("check_docs", ROOT / "scripts/check-docs.py")
cd = importlib.util.module_from_spec(spec)
sys.modules["check_docs"] = cd
spec.loader.exec_module(cd)

TABLE = """# Repo

## Start here

| Task | Doc |
|---|---|
| Use | [docs/api.md](docs/api.md) |

## Route by task

| Task | Doc |
|---|---|
| Use | [api](docs/api.md) |
"""


class Repo:
    def __init__(self, files: dict[str, str]):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        files = {"README.md": TABLE, "AGENTS.md": TABLE, "docs/api.md": "# API\n", **files}
        for rel, text in files.items():
            p = self.root / rel
            p.parent.mkdir(parents=True, exist_ok=True)
            p.write_text(text, encoding="utf-8")
        self.files = sorted(files)

    def check(self) -> list[str]:
        md = [f for f in self.files if f.endswith(".md")]
        problems, _ = cd.check(self.root, md, self.files)
        return problems

    def close(self):
        self._tmp.cleanup()


class SlugTest(unittest.TestCase):
    def test_punctuation(self):
        self.assertEqual(cd.slug("Run, deploy & back up!"), "run-deploy--back-up")
        self.assertEqual(cd.slug("What's new? (v4.0.0)"), "whats-new-v400")

    def test_backticks_and_markup(self):
        self.assertEqual(cd.slug("The `AF_PLAYBOOK_*` inputs"), "the-af_playbook_-inputs")
        self.assertEqual(cd.slug("**Bold** and _em_ [link](x.md)"), "bold-and-em-link")
        self.assertEqual(cd.slug("snake_case <code>tag</code>"), "snake_case-tag")

    def test_unicode(self):
        self.assertEqual(cd.slug("Café — Über"), "café--über")

    def test_duplicates(self):
        a = cd.anchors("# Setup\n\n## Setup\n\n### Setup\n\nTitle\n=====\n")
        self.assertEqual(a, {"setup", "setup-1", "setup-2", "title"})

    def test_duplicates_skip_taken_suffix(self):
        a = cd.anchors("# Setup\n\n# Setup-1\n\n# Setup\n")
        self.assertEqual(a, {"setup", "setup-1", "setup-2"})

    def test_front_matter_skipped(self):
        text = "---\nname: x\nlink: \"[a](missing.md)\"\n---\n\n# Real\n"
        self.assertEqual(cd.anchors(text), {"real"})
        self.assertEqual(cd.links(cd.strip_code(text)), [])

    def test_explicit_ids(self):
        a = cd.anchors('<a id="Custom"></a>\n<a name="old-name"></a>\n<div id="box"></div>\n')
        self.assertEqual(a, {"custom", "old-name", "box"})


class CodeSkipTest(unittest.TestCase):
    def test_fences_and_inline(self):
        text = "a\n```sh\n[x](missing.md)\n```\n~~~\n[y](gone.md)\n~~~\n`[z](nope.md)` [ok](real.md)\n"
        self.assertEqual([t for _, t in cd.links(cd.strip_code(text))], ["real.md"])

    def test_heading_in_fence_is_not_an_anchor(self):
        self.assertEqual(cd.anchors("```\n# not a heading\n```\n# Real\n"), {"real"})

    def test_list_item_of_one_code_span_makes_no_setext_anchor(self):
        self.assertEqual(cd.anchors("# Real\n\nA line of prose\n- `a/`\n"), {"real"})
        self.assertEqual(cd.anchors("# Real\n\nTitle\n---\n"), {"real", "title"})

    def test_comment_opener_in_code_span(self):
        text = "Use `<!--` to open.\n\n[bad](missing.md)\n\n-->\n"
        self.assertEqual(cd.links(cd.strip_code(text)), [(3, "missing.md")])

    def test_comment_opener_in_fence(self):
        text = "```\n<!--\n```\n[bad](missing.md)\n-->\n"
        self.assertEqual(cd.links(cd.strip_code(text)), [(4, "missing.md")])

    def test_line_numbers_kept(self):
        text = "<!--\n[c](c.md)\n-->\n```\nx\n```\n[l](l.md)\n"
        self.assertEqual(cd.links(cd.strip_code(text)), [(7, "l.md")])


class LinkTest(unittest.TestCase):
    def run_repo(self, files):
        repo = Repo(files)
        self.addCleanup(repo.close)
        return repo.check()

    def test_schemes_skipped(self):
        self.assertEqual(self.run_repo({"x.md": "[a](https://e.com/x) [b](mailto:a@b) [c](//cdn/x) <a href=\"http://x\">x</a>\n"}), [])

    def test_broken_file(self):
        self.assertEqual(self.run_repo({"guide/x.md": "Intro\n\n[a](../missing.md)\n"}),
                         ["guide/x.md:3: broken link ../missing.md"])

    def test_outside_repo(self):
        self.assertEqual(self.run_repo({"x.md": "[a](../../etc/passwd)\n"}),
                         ["x.md:1: broken link ../../etc/passwd"])

    def test_dotdot_prefixed_name_inside_repo(self):
        self.assertEqual(self.run_repo({"..notes.md": "# N\n", "x.md": "[a](..notes.md)\n"}), [])

    def test_broken_link_after_code_span_comment_opener(self):
        self.assertEqual(self.run_repo({"x.md": "Use `<!--` here.\n\n[a](missing.md)\n"}),
                         ["x.md:3: broken link missing.md"])

    def test_good_links(self):
        files = {"guide/x.md": "[a](../docs/api.md) [b](/README.md) [c](<my file.md> \"t\") ![i](../README.md)\n[ref]: ./my%20file.md\n<img src=\"../docs/api.md\">\n[d](my%20file.md)\n",
                 "guide/my file.md": "# Hi\n"}
        self.assertEqual(self.run_repo(files), [])

    def test_broken_anchor(self):
        self.assertEqual(self.run_repo({"x.md": "# Top\n\n[a](docs/api.md#nope) [b](docs/api.md#API)\n"}),
                         ["x.md:3: broken anchor docs/api.md#nope"])

    def test_same_file_anchor(self):
        self.assertEqual(self.run_repo({"x.md": "# Top\n\n## Next step\n\n[a](#next-step) [b](#missing)\n"}),
                         ["x.md:5: broken anchor #missing"])

    def test_explicit_id_anchor(self):
        self.assertEqual(self.run_repo({"x.md": '<a id="pin"></a>\n\n[a](#pin)\n'}), [])

    def test_non_markdown_fragment_unchecked(self):
        self.assertEqual(self.run_repo({"spec.yaml": "x: 1\n", "x.md": "[a](spec.yaml#/paths/x)\n"}), [])


class RouteTableTest(unittest.TestCase):
    def test_missing_doc(self):
        repo = Repo({"docs/operate.md": "# Operate\n", "llms.txt": "x\n", "docs/recipes/curl.md": "# c\n",
                     "docs/sub/deep.md": "# nested\n"})
        self.addCleanup(repo.close)
        self.assertEqual(repo.check(), [
            'README.md: route table "Start here" does not name docs/operate.md',
            'README.md: route table "Start here" does not name docs/recipes/curl.md',
            'README.md: route table "Start here" does not name docs/sub/deep.md',
            'README.md: route table "Start here" does not name llms.txt',
            'AGENTS.md: route table "Route by task" does not name docs/operate.md',
            'AGENTS.md: route table "Route by task" does not name docs/recipes/curl.md',
            'AGENTS.md: route table "Route by task" does not name docs/sub/deep.md',
            'AGENTS.md: route table "Route by task" does not name llms.txt',
        ])

    def test_directory_with_a_readme_is_named_by_it(self):
        repo = Repo({"docs/README.md": "# Index\n", "docs/rules/README.md": "# Rules\n", "docs/rules/a.md": "# A\n",
                     "docs/rules/deep/b.md": "# B\n"})
        self.addCleanup(repo.close)
        self.assertEqual(repo.check(), [
            "docs/rules/README.md: does not link to docs/rules/a.md; the route tables name the directory by this file, "
            "so it lists every doc beside it",
            'README.md: route table "Start here" does not name docs/README.md',
            'README.md: route table "Start here" does not name docs/rules/README.md',
            'README.md: route table "Start here" does not name docs/rules/deep/b.md',
            'AGENTS.md: route table "Route by task" does not name docs/README.md',
            'AGENTS.md: route table "Route by task" does not name docs/rules/README.md',
            'AGENTS.md: route table "Route by task" does not name docs/rules/deep/b.md',
        ])

    def test_directory_readme_that_links_its_docs(self):
        repo = Repo({"docs/rules/README.md": "# Rules\n\n[a](a.md)\n", "docs/rules/a.md": "# A\n"})
        self.addCleanup(repo.close)
        self.assertEqual([p for p in repo.check() if "does not link" in p], [])

    def test_missing_table(self):
        repo = Repo({"AGENTS.md": "# Agents\n\n## Route by task\n\nNo table.\n"})
        self.addCleanup(repo.close)
        self.assertEqual(repo.check(), ['AGENTS.md: no route table under "## Route by task"'])

DOC = "# Doc\n\nWhat it covers.\n"
KEY = "AF" + "OSS-12"
CONTENTS = "\n| Section | Read when |\n|---|---|\n| [One](#one) | Always |\n"


def filled(head: str, size: int) -> str:
    return head + ("A sentence.\n" * size)[:size - len(head)]


class ScopeTest(unittest.TestCase):
    def test_docs(self):
        for rel in ("README.md", "AGENTS.md", "AGENT-INSTALL.md", "AGENT-INSTALL-STACK.md", "docs/api.md",
                    "docs/integrations/hermes.md", "conformance/README.md", "scripts/npm/README.md"):
            self.assertTrue(cd.is_doc(rel), rel)

    def test_not_docs(self):
        for rel in ("docs/recipes/http-curl.md", "skills/agentfeedback/SKILL.md", "docs/openapi.yaml",
                    "skills/agentfeedback-docs/references/docs/api.md", "internal/skillgen/source/setup.md",
                    ".agents/skills/plane-cli/SKILL.md", "sub/README.md", "sub/AGENT-INSTALL.md"):
            self.assertFalse(cd.is_doc(rel), rel)


class ShapeTest(unittest.TestCase):
    def test_line_at_and_over_the_cap(self):
        self.assertEqual(cd.check_shape("d.md", DOC + "x" * 400 + "\n"), [])
        problems = cd.check_shape("d.md", DOC + "x" * 401 + "\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("d.md:4: a line of 401 characters; the cap is 400", problems[0])
        self.assertIn("rule 6", problems[0])

    def test_table_row_has_its_own_cap(self):
        head = DOC + "| a |\n|---|\n"
        self.assertEqual(cd.check_shape("d.md", head + "| " + "x" * 1196 + " |\n"), [])
        problems = cd.check_shape("d.md", head + "  | " + "x" * 1200 + " |\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("d.md:6: a table row of 1206 characters; the cap is 1200", problems[0])

    def test_pipe_line_outside_a_table_is_a_line(self):
        problems = cd.check_shape("d.md", DOC + "| " + "x" * 500 + "\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("a line of 502 characters; the cap is 400", problems[0])

    def test_crlf_line_end_is_not_counted(self):
        self.assertEqual(cd.check_shape("d.md", "# Doc\r\n\r\n" + "x" * 400 + "\r\n"), [])

    def test_indented_fence_exempt(self):
        self.assertEqual(cd.check_shape("d.md", DOC + "- item\n\n      ```\n      " + "x" * 900 + "\n      ```\n"), [])

    def test_html_comment_counts(self):
        self.assertEqual(len(cd.check_shape("d.md", DOC + "<!-- " + "x" * 400 + " -->\n")), 1)

    def test_fenced_block_exempt(self):
        self.assertEqual(cd.check_shape("d.md", DOC + "```\n" + "x" * 900 + "\n```\n"), [])

    def test_nested_fence_does_not_reopen(self):
        text = DOC + "````\n```\n" + "x" * 900 + "\n```\n" + "y" * 900 + "\n````\n" + "z" * 401 + "\n"
        problems = cd.check_shape("d.md", text)
        self.assertEqual(len(problems), 1)
        self.assertIn("d.md:10:", problems[0])

    def test_long_code_span_counts(self):
        self.assertEqual(len(cd.check_shape("d.md", DOC + "`" + "x" * 400 + "`\n")), 1)

    def test_long_doc_needs_contents_table(self):
        body = "\n## One\n\n" + ("A sentence.\n" * 2000)
        problems = cd.check_shape("d.md", DOC + body)
        self.assertEqual(len(problems), 1)
        self.assertIn("no contents table before the first level-2 heading", problems[0])
        table = "\n| Section | Read when |\n|---|---|\n| [One](#one) | Always |\n"
        self.assertEqual(cd.check_shape("d.md", DOC + table + body), [])

    def test_contents_table_names_every_section(self):
        table = "\n| Section | Read when |\n|---|---|\n| [One](#one) | Always |\n"
        body = "\n## One\n\n" + ("A sentence.\n" * 2000) + "\n## Two `x`\n\nText.\n\n### Deeper\n"
        problems = cd.check_shape("d.md", DOC + table + body)
        self.assertEqual(len(problems), 1)
        self.assertIn("the contents table has no row that links to #two-x", problems[0])
        table += "| [Two](#Two-%60x%60) | Sometimes |\n".replace("%60", "")
        self.assertEqual(cd.check_shape("d.md", DOC + table + body), [])

    def test_contents_pipe_line_without_a_delimiter_row_is_no_table(self):
        body = "\n| [One](#one) | x |\n\n## One\n\n" + ("A sentence.\n" * 2000)
        self.assertEqual(len(cd.check_shape("d.md", DOC + body)), 1)

    def test_setext_section_ends_the_contents_area(self):
        table = "\n| Section | Read when |\n|---|---|\n| [One](#one) | Always |\n"
        body = "\nOne\n---\n" + table + "\n" + ("A sentence.\n" * 2000)
        problems = cd.check_shape("d.md", DOC + body)
        self.assertEqual(len(problems), 1)
        self.assertIn("no contents table", problems[0])

    def test_list_item_of_one_code_span_is_no_setext_underline(self):
        text = filled(DOC + CONTENTS + "\n## One\n\n- `a/`\n  what it holds\n- `b/`\n  the same\n\n", 20000)
        self.assertEqual(cd.check_shape("d.md", text), [])

    def test_contents_table_after_the_first_section_does_not_count(self):
        body = "\n## One\n\n| [One](#one) | x |\n\n" + ("A sentence.\n" * 2000)
        self.assertEqual(len(cd.check_shape("d.md", DOC + body)), 1)

    def test_contents_table_in_a_fence_does_not_count(self):
        body = "\n```\n| [One](#one) | x |\n```\n\n## One\n\n" + ("A sentence.\n" * 2000)
        self.assertEqual(len(cd.check_shape("d.md", DOC + body)), 1)

    def test_short_doc_needs_none(self):
        self.assertEqual(cd.check_shape("d.md", DOC + "\n## One\n\nText.\n"), [])

    def test_long_doc_without_sections(self):
        problems = cd.check_shape("d.md", DOC + "A sentence.\n" * 2000)
        self.assertEqual(len(problems), 1)
        self.assertIn("no level-2 section", problems[0])

    def test_contents_table_from_20000_bytes(self):
        self.assertEqual(cd.check_shape("d.md", filled(DOC + "\n## One\n\n", 19999)), [])
        problems = cd.check_shape("d.md", filled(DOC + "\n## One\n\n", 20000))
        self.assertEqual(len(problems), 1)
        self.assertIn("20000 bytes and no contents table", problems[0])

    def test_doc_cap(self):
        head = DOC + CONTENTS + "\n## One\n\n"
        self.assertEqual(cd.check_shape("d.md", filled(head, 60000)), [])
        problems = cd.check_shape("d.md", filled(head, 60001))
        self.assertEqual(len(problems), 1)
        self.assertIn("d.md: 60001 bytes; the cap is 60000", problems[0])

    def test_agents_file_has_its_own_cap(self):
        self.assertEqual(cd.check_shape("AGENTS.md", filled(DOC, 8000)), [])
        problems = cd.check_shape("AGENTS.md", filled(DOC, 8001))
        self.assertEqual(len(problems), 1)
        self.assertIn("AGENTS.md: 8001 bytes; the cap is 8000", problems[0])
        self.assertIn("rule 2", problems[0])
        self.assertEqual(cd.check_shape("d.md", filled(DOC, 8001)), [])

    def test_release_notes_are_not_counted(self):
        text = filled(DOC + "\n## One\n\nText.\n\n## v1.0.0\n\n", 70000)
        self.assertEqual(cd.check_shape("docs/releases.md", text), [])
        self.assertEqual(len(cd.check_shape("d.md", text)), 2)

    def test_release_notes_counted_part_includes_its_last_line_end(self):
        notes = "## v1.0.0\n\nText.\n"
        below = filled(DOC + "\n## One\n\n", 19998) + "\n"
        self.assertEqual(cd.check_shape("docs/releases.md", below + notes), [])
        at = filled(DOC + "\n## One\n\n", 19999) + "\n"
        problems = cd.check_shape("docs/releases.md", at + notes)
        self.assertEqual(len(problems), 1)
        self.assertIn("docs/releases.md: 20000 bytes and no contents table", problems[0])

    def test_releases_without_a_version_heading_is_counted_whole(self):
        self.assertEqual(cd.check_shape("docs/releases.md", filled(DOC + "\n## One\n\n", 19999)), [])
        self.assertEqual(len(cd.check_shape("docs/releases.md", filled(DOC + "\n## One\n\n", 20000))), 1)

    def test_release_contents_table_links_the_sections_before_the_notes(self):
        body = filled("\n## One\n\n", 20000) + "\n## v1.0.0\n\nText.\n"
        problems = cd.check_shape("docs/releases.md", DOC + body)
        self.assertEqual(len(problems), 1)
        self.assertIn("no contents table before the first level-2 heading", problems[0])
        self.assertEqual(cd.check_shape("docs/releases.md", DOC + CONTENTS + body), [])

    def test_version_heading_in_a_fence_does_not_end_the_counted_part(self):
        head = DOC + "\n## One\n\n```\n## v1.2.3\n```\n\n"
        problems = cd.check_shape("docs/releases.md", filled(head, 20000) + "\n## v1.0.0\n\nText.\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("no contents table before the first level-2 heading", problems[0])


class OpeningTest(unittest.TestCase):
    def test_title_then_paragraph(self):
        self.assertEqual(cd.check_opening("d.md", DOC + "\n## One\n"), [])

    def test_command_block_before_the_paragraph(self):
        self.assertEqual(cd.check_opening("d.md", "# Doc\n\n```bash\nrun\n```\n\nWhat it covers.\n\n## One\n"), [])

    def test_no_title(self):
        self.assertEqual(cd.check_opening("d.md", "Text first.\n\n# Doc\n"),
                         ["d.md: the first line is not a level-1 title (docs/contributing/writing.md, rule 3)"])

    def test_level_two_first(self):
        self.assertEqual(len(cd.check_opening("d.md", "## Doc\n\nText.\n")), 1)

    def test_empty(self):
        self.assertEqual(len(cd.check_opening("d.md", "\n")), 1)

    def test_title_not_on_the_first_line(self):
        for text in ("\n# Doc\n\nText.\n", "<!-- note -->\n# Doc\n\nText.\n", "---\ntitle: x\n---\n# Doc\n\nText.\n",
                     "#Doc\n\nText.\n", "#\n\nText.\n"):
            self.assertEqual(cd.check_opening("d.md", text),
                             ["d.md: the first line is not a level-1 title (docs/contributing/writing.md, rule 3)"], text)

    def test_setext_section_ends_the_opening(self):
        self.assertEqual(len(cd.check_opening("d.md", "# Doc\n\nOne\n---\n\nText.\n")), 1)
        self.assertEqual(cd.check_opening("d.md", "# Doc\n\nCovers it.\n\nOne\n---\n"), [])

    def test_heading_straight_after_title(self):
        problems = cd.check_opening("d.md", "# Doc\n\n## One\n\nText.\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("no paragraph before the first level-2 heading", problems[0])

    def test_only_code_table_or_comment_is_no_paragraph(self):
        for body in ("```\nwords here\n```\n", "| a | b |\n|---|---|\n", "<!-- words here -->\n", "`code`\n", "123\n",
                     "### Deeper heading\n", "- a list item\n", "1. a numbered item\n", "> a quote\n", "<p>html words</p>\n",
                     "[ref]: https://example.com\n"):
            self.assertEqual(len(cd.check_opening("d.md", "# Doc\n\n" + body + "\n## One\n")), 1, body)

    def test_doc_without_sections(self):
        self.assertEqual(cd.check_opening("d.md", DOC), [])
        self.assertEqual(len(cd.check_opening("d.md", "# Doc\n")), 1)


class ReachTest(unittest.TestCase):
    def reach(self, files: dict[str, str]) -> list[str]:
        repo = Repo(files)
        self.addCleanup(repo.close)
        return cd.check_reachability(repo.root, {f: t for f, t in files.items() if cd.is_doc(f)})

    def test_missing_index(self):
        self.assertEqual(len(self.reach({"docs/a.md": DOC})), 1)

    def test_link_chain_and_orphan(self):
        problems = self.reach({"docs/README.md": DOC + "[a](a.md)\n", "docs/a.md": DOC + "[b](sub/b.md#x)\n",
                               "docs/sub/b.md": DOC, "docs/orphan.md": DOC})
        self.assertEqual(len(problems), 1)
        self.assertTrue(problems[0].startswith("docs/orphan.md: not reachable from docs/README.md"))

    def test_code_span_path_counts_in_the_index_only(self):
        files = {"docs/README.md": DOC + "`AGENTS.md` and [a](a.md)\n", "AGENTS.md": DOC,
                 "docs/a.md": DOC + "`README.md`\n", "README.md": DOC}
        self.assertEqual([p.split(":")[0] for p in self.reach(files)], ["README.md"])

    def test_index_code_span_in_a_comment_is_no_edge(self):
        files = {"docs/README.md": DOC + "<!-- `AGENTS.md` -->\n", "AGENTS.md": DOC}
        self.assertEqual([p.split(":")[0] for p in self.reach(files)], ["AGENTS.md"])

    def test_reference_definition_is_no_edge(self):
        files = {"docs/README.md": DOC + "[a]: a.md\n", "docs/a.md": DOC}
        self.assertEqual([p.split(":")[0] for p in self.reach(files)], ["docs/a.md"])

    def test_html_attribute_is_an_edge(self):
        self.assertEqual(self.reach({"docs/README.md": DOC + '<a href="a.md">a</a>\n', "docs/a.md": DOC}), [])

    def test_index_code_span_naming_a_missing_doc(self):
        problems = self.reach({"docs/README.md": DOC + "`docs/gone.md` and `*.md` and `not a path.md`\n"})
        self.assertEqual(len(problems), 1)
        self.assertTrue(problems[0].startswith("docs/README.md:4: names docs/gone.md, which does not exist"), problems[0])

    def test_link_in_code_or_fence_is_no_edge(self):
        files = {"docs/README.md": DOC + "`[a](a.md)`\n\n```\n[a](a.md)\n```\n", "docs/a.md": DOC}
        self.assertEqual(len(self.reach(files)), 1)

    def test_directory_link_reaches_its_readme(self):
        self.assertEqual(self.reach({"docs/README.md": DOC + "[c](../conformance)\n", "conformance/README.md": DOC}), [])

    def test_generated_doc_need_not_be_reached(self):
        self.assertEqual(self.reach({"docs/README.md": DOC, "docs/recipes/x.md": DOC}), [])


class TicketTest(unittest.TestCase):
    def tickets(self, files: dict[str, str]) -> list[str]:
        repo = Repo(files)
        self.addCleanup(repo.close)
        return cd.check_tickets(repo.root, sorted(files))

    def test_key_in_any_file(self):
        problems = self.tickets({"a.go": "// see " + KEY + "\n", "b.md": "AF" + "DEV-7 and AF" + "-3\n"})
        self.assertEqual(len(problems), 2)
        self.assertIn("a.go:1: the ticket key " + KEY, problems[0])
        self.assertIn("rule 13", problems[0])

    def test_not_a_key(self):
        text = "AF" + "OSS-<n> x" + KEY + " " + KEY + "a LEAF-12 sha-af-12 AF" + "OSS-x UTF-8 0xAF-1 _" + KEY + "\n"
        self.assertEqual(self.tickets({"a.md": text}), [])

    def test_key_after_a_hyphen(self):
        self.assertEqual(len(self.tickets({"a.md": "fix-" + KEY + "\n"})), 1)

    def test_symlink_skipped(self):
        repo = Repo({"real.txt": KEY + "\n"})
        self.addCleanup(repo.close)
        (repo.root / "link.txt").symlink_to("real.txt")
        self.assertEqual(len(cd.check_tickets(repo.root, ["link.txt", "real.txt"])), 1)

    def test_key_in_punctuation(self):
        self.assertEqual(len(self.tickets({"a.md": "(" + KEY + "), feat/" + KEY + "-slug\n"})), 1)

    def test_delivery_skill_exempt(self):
        self.assertEqual(self.tickets({".agents/skills/deliver-ticket/x.yaml": KEY + "\n"}), [])

    def test_binary_file_skipped(self):
        repo = Repo({})
        self.addCleanup(repo.close)
        (repo.root / "x.bin").write_bytes(b"\xff\xfe" + KEY.encode())
        self.assertEqual(cd.check_tickets(repo.root, ["x.bin", "gone.txt"]), [])


class PointerTest(unittest.TestCase):
    def pointers(self, files: dict[str, str]) -> tuple[list[str], int]:
        repo = Repo({"docs/api.md": "# API\n\n## Create a row\n", **files})
        self.addCleanup(repo.close)
        return cd.check_pointers(repo.root, sorted(files))

    def test_resolves(self):
        problems, count = self.pointers({"a.go": '// docs/api.md#create-a-row\nx := "see docs/api.md"\n',
                                         "s.sh": "die 'read AGENT-INSTALL.md#step-1'\n",
                                         "AGENT-INSTALL.md": "# I\n\n## Step 1\n"})
        self.assertEqual(problems, [])
        self.assertEqual(count, 3)

    def test_missing_file_and_anchor(self):
        problems, _ = self.pointers({"a.go": "// docs/gone.md#x\n// docs/api.md#gone\n"})
        self.assertEqual(len(problems), 2)
        self.assertIn("a.go:1: cites docs/gone.md, which does not exist", problems[0])
        self.assertIn("a.go:2: cites docs/api.md#gone, which is not a heading of that file", problems[1])
        self.assertIn("rule 7", problems[1])

    def test_relative_and_variable_prefixes(self):
        problems, count = self.pointers({"a.sh": "cat ./docs/gone.md ../../docs/gone.md $ROOT/docs/gone.md ${ROOT}/docs/gone.md\n"})
        self.assertEqual((len(problems), count), (4, 4))

    def test_fragment_is_read_whole_and_decoded(self):
        files = {"docs/api.md": "# API\n\n## Create a row\n\n## Café: a/b\n",
                 "a.go": "// docs/api.md#create-a-row.\n// docs/api.md#caf%C3%A9-ab\n// docs/api.md#create-a-row/x\n"}
        repo = Repo(files)
        self.addCleanup(repo.close)
        problems, count = cd.check_pointers(repo.root, ["a.go"])
        self.assertEqual(count, 3)
        self.assertEqual(len(problems), 1)
        self.assertIn("a.go:3: cites docs/api.md#create-a-row/x", problems[0])

    def test_conformance_readme_is_read(self):
        problems, _ = self.pointers({"conformance/README.md": "# C\n\nSee docs/gone.md.\n"})
        self.assertEqual(len(problems), 1)

    def test_release_notes_heading_in_a_fence_is_not_the_cutoff(self):
        text = "# Releases\n\n```\n## v1.0.0\n```\n\ndocs/gone.md\n\n## v2.0.0\n\ndocs/also-gone.md\n"
        problems, _ = self.pointers({"docs/releases.md": text})
        self.assertEqual(len(problems), 1)
        self.assertIn("docs/releases.md:7:", problems[0])

    def test_markdown_code_span_is_a_pointer(self):
        problems, _ = self.pointers({"AGENTS.md": "# A\n\nRead `docs/gone.md`.\n"})
        self.assertEqual(len(problems), 1)

    def test_not_pointers(self):
        text = "docs/*.md https://example.com/blob/main/docs/gone.md x/docs/gone.md mydocs/gone.md docs/gone.mdx\n"
        self.assertEqual(self.pointers({"a.go": text}), ([], 0))

    def test_exempt_files(self):
        gone = "docs/gone.md\n"
        files = {"a_test.go": 'x := "' + gone.strip() + '"\n', "tests/t.py": gone, "pkg/x/testdata/f.json": gone, "conformance/f.json": gone,
                 "plugins/p.md": gone, ".agents/skills/s/SKILL.md": gone, "skills/agentfeedback-docs/r.md": gone}
        self.assertEqual(self.pointers(files), ([], 0))

    def test_delivery_sidecar_is_read(self):
        files = {".agents/skills/deliver-ticket/deliver-ticket.yaml": "source: \"docs/api.md#gone lists the steps\"\n",
                 ".agents/skills/deliver-ticket/SKILL.md": "docs/gone.md\n"}
        problems, count = self.pointers(files)
        self.assertEqual(count, 1)
        self.assertEqual(len(problems), 1)
        self.assertIn(".agents/skills/deliver-ticket/deliver-ticket.yaml:1: cites docs/api.md#gone, which is not a heading",
                      problems[0])

    def test_pointer_comment_in_a_test_is_read(self):
        files = {"a_test.go": "// docs/gone.md#x\n\t// docs/api.md#gone\n// docs/api.md#create-a-row\n// see docs/gone.md#x\n",
                 "tests/t.py": "# docs/gone.md#x\nx = 'docs/gone.md#x'  # docs/gone.md#x\n"}
        problems, count = self.pointers(files)
        self.assertEqual([p.split(": ")[0] for p in problems], ["a_test.go:1", "a_test.go:2", "tests/t.py:1"])
        self.assertEqual(count, 4)

    def test_release_notes_exempt_from_first_version_heading(self):
        text = "# Releases\n\ndocs/gone.md\n\n## v2.0.0\n\ndocs/also-gone.md\n"
        problems, _ = self.pointers({"docs/releases.md": text})
        self.assertEqual(len(problems), 1)
        self.assertIn("docs/releases.md:3:", problems[0])


class ListedFilesTest(unittest.TestCase):
    RAW = "https://raw.githubusercontent.com/owner/repo/"

    def listed(self, text: str) -> list[str]:
        files = {"docs/README.md": DOC + "[api](api.md) `README.md` `AGENTS.md`\n", "docs/api.md": DOC,
                 "README.md": DOC, "AGENTS.md": DOC, "llms.txt": text}
        repo = Repo(files)
        self.addCleanup(repo.close)
        return cd.check_rules(repo.root, [f for f in sorted(files) if f.endswith(".md")], sorted(files))[0]

    def test_existing_file(self):
        self.assertEqual(self.listed(f"# X\n\n- [api]({self.RAW}main/docs/api.md): the API\n"), [])

    def test_missing_file(self):
        problems = self.listed(f"# X\n\n- [a]({self.RAW}main/docs/gone.md): a\n- [b]({self.RAW}main/../docs/api.md): b\n")
        self.assertEqual(len(problems), 2)
        self.assertIn("llms.txt:3: lists docs/gone.md, which does not exist", problems[0])
        self.assertIn("llms.txt:4: lists ../docs/api.md, which does not exist", problems[1])

    def test_trailing_punctuation_is_not_part_of_the_path(self):
        for mark in (".", ",", ";", ":", "**"):
            with self.subTest(mark=mark):
                self.assertEqual(self.listed(f"See {self.RAW}main/docs/api.md{mark} More text.\n"), [])
        problems = self.listed(f"See {self.RAW}main/docs/gone.md.\n")
        self.assertEqual(len(problems), 1)
        self.assertIn("llms.txt:1: lists docs/gone.md, which does not exist", problems[0])

    def test_other_urls_are_ignored(self):
        self.assertEqual(self.listed(f"{self.RAW}v4.0.0/docs/gone.md\nhttps://example.com/owner/repo/main/docs/gone.md\n"), [])


class RulesTest(unittest.TestCase):
    def test_clean_tree(self):
        files = {"docs/README.md": DOC + "[api](api.md) `README.md` `AGENTS.md`\n", "docs/api.md": DOC,
                 "README.md": DOC, "AGENTS.md": DOC, "skills/x/SKILL.md": "no title, " + "x" * 500 + "\n"}
        repo = Repo(files)
        self.addCleanup(repo.close)
        md = [f for f in sorted(files) if f.endswith(".md")]
        self.assertEqual(cd.check_rules(repo.root, md, sorted(files)), ([], 4, 0))

    def test_non_utf8_doc_is_a_problem_not_a_crash(self):
        repo = Repo({"docs/README.md": DOC + "`README.md` `AGENTS.md` [api](api.md)\n", "README.md": TABLE + "[bad](docs/bad.md)\n",
                     "AGENTS.md": TABLE + "[bad](docs/bad.md)\n", "docs/api.md": DOC})
        self.addCleanup(repo.close)
        (repo.root / "docs/bad.md").write_bytes(b"# \xff\n")
        files = ["AGENTS.md", "README.md", "docs/README.md", "docs/api.md", "docs/bad.md"]
        problems, _ = cd.check(repo.root, files, files)
        self.assertIn("docs/bad.md: not a readable UTF-8 text file", problems)
        self.assertEqual([p for p in cd.check_rules(repo.root, files, files)[0] if "bad.md" in p], [])


class RunTest(unittest.TestCase):
    def test_this_repository_passes(self):
        problems, summary = cd.run(ROOT)
        self.assertEqual(problems, [])
        self.assertRegex(summary, r"^check-docs: \d+ files, \d+ links, route tables complete, "
                                  r"\d+ docs within the writing rules, \d+ doc pointers resolve$")


if __name__ == "__main__":
    unittest.main()
