#!/usr/bin/env python3
"""Tests for scripts/playbooks.py: the parser, the structure check, the
placeholder and release rewrites. No Docker; the container run is
`just playbooks`.

Usage: python3 tests/playbooks/test_playbooks.py
"""

import hashlib
import importlib.util
import shlex
import shutil
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("playbooks", ROOT / "scripts/playbooks.py")
pb = importlib.util.module_from_spec(spec)
sys.modules["playbooks"] = pb
spec.loader.exec_module(pb)

STUB = """# A stub playbook

Intro text, belongs to no step.

```text
an example, not a command
```

## Step 0: First

```sh
echo zero
```

**Verify:** prints zero.

**Outcome:**

```json
{"step": "0", "status": "ok"}
```

## Step 1: Branch

### Step 1.1: Chosen

```sh
echo one
```

**Verify:** prints one.

**Outcome:**

```json
{"step": "1.1", "status": "ok"}
```

### Step 1.2: For humans

```text
nothing to run
```

**Verify:** the human confirms.

**Outcome:**

```json
{"step": "1.2", "status": "ok"}
```
"""

ROUTES = {"stub": [pb.Entry("stub.md", "0", "u"), pb.Entry("stub.md", "1.1", "u")]}


def problems(text, routes=ROUTES, excluded=None):
    return pb.check({"stub.md": text}, routes, excluded or {})


class Parse(unittest.TestCase):
    def test_steps_blocks_and_outcomes(self):
        steps = pb.parse(STUB)
        self.assertEqual(list(steps), [pb.OUTSIDE, "0", "1", "1.1", "1.2"])
        self.assertEqual(steps["0"].sh(), ["echo zero"])
        self.assertEqual(steps["1"].sh(), [])
        self.assertEqual(steps["1.1"].outcomes(), ['{"step": "1.1", "status": "ok"}'])
        self.assertEqual(steps["1.2"].sh(), [])

    def test_unterminated_fence(self):
        with self.assertRaises(pb.GateError):
            pb.parse("## Step 0: x\n\n```sh\necho\n")

    def test_indented_fence(self):
        with self.assertRaisesRegex(pb.GateError, "indented fence"):
            pb.parse("## Step 0: x\n\n   ```sh\n   echo\n   ```\n")


class Check(unittest.TestCase):
    def test_stub_is_clean(self):
        self.assertEqual(problems(STUB), [])

    def test_removed_outcome_fails(self):
        broken = STUB.replace('**Outcome:**\n\n```json\n{"step": "1.1", "status": "ok"}\n```\n', "")
        self.assertNotEqual(broken, STUB)
        self.assertTrue(any("step 1.1: no single **Outcome:**" in p for p in problems(broken)), problems(broken))

    def test_removed_outcome_marker_fails(self):
        broken = STUB.replace("**Verify:** prints one.\n\n**Outcome:**", "**Verify:** prints one.")
        self.assertTrue(any("step 1.1: no single **Outcome:**" in p for p in problems(broken)), problems(broken))

    def test_outcome_not_json_fails(self):
        broken = STUB.replace('{"step": "0", "status": "ok"}', '{"step": "0", "status": ok}')
        self.assertTrue(any("step 0: the outcome is not JSON" in p for p in problems(broken)))

    def test_outcome_names_another_step_fails(self):
        broken = STUB.replace('{"step": "0", "status": "ok"}', '{"step": "9", "status": "ok"}')
        self.assertTrue(any('"step": "0"' in p for p in problems(broken)))

    def test_missing_verify_fails(self):
        broken = STUB.replace("**Verify:** prints zero.\n", "")
        self.assertTrue(any("step 0: 0 **Verify:**" in p for p in problems(broken)))

    def test_second_command_fails(self):
        broken = STUB.replace("echo zero\n```", "echo zero\n```\n\n```sh\necho again\n```")
        self.assertTrue(any("step 0: 2 sh blocks" in p for p in problems(broken)))

    def test_unrouted_block_fails(self):
        extra = STUB + "\n## Step 2: New\n\n```sh\necho two\n```\n"
        self.assertTrue(any("step 2: an sh block no route runs" in p for p in problems(extra)))
        self.assertFalse(any("no route runs" in p for p in problems(extra, excluded={("stub.md", "2"): "reason"})))

    def test_sh_outside_every_step_fails(self):
        broken = STUB.replace("```text\nan example", "```sh\nan example")
        self.assertTrue(any("outside every step" in p for p in problems(broken)), problems(broken))
        broken = STUB + "\n## Notes\n\n```sh\necho after\n```\n"
        self.assertTrue(any("outside every step" in p for p in problems(broken)), problems(broken))

    def test_excluded_step_structure_is_checked(self):
        extra = STUB + "\n## Step 2: New\n\n```sh\necho two\n```\n"
        found = problems(extra, excluded={("stub.md", "2"): "reason"})
        self.assertTrue(any("step 2: 0 **Verify:**" in p for p in found), found)
        self.assertTrue(any("step 2: no single **Outcome:**" in p for p in found), found)
        self.assertEqual(problems(STUB, excluded={("stub.md", "1.2"): "for humans"}), [])

    def test_route_names_missing_step(self):
        routes = {"stub": ROUTES["stub"] + [pb.Entry("stub.md", "3", "u")]}
        self.assertTrue(any("step 3, which the playbook does not have" in p for p in problems(STUB, routes)))

    def cited(self, prose):
        routes = {"stub": [pb.Entry(pb.CLIENT, "0", "u"), pb.Entry(pb.CLIENT, "1.1", "u")]}
        return pb.check({pb.CLIENT: STUB, pb.STACK: "# Stack\n\n" + prose + "\n"}, routes, {})

    def test_known_client_step_number_passes(self):
        self.assertEqual(self.cited("Run client step 1.1, then client steps 0 and 1.2."), [])

    def test_unknown_client_step_number_fails(self):
        self.assertEqual(self.cited("Run client step 0.\nClient step 9.9's row proves it."),
                         [f"{pb.STACK}: line 4 cites client step 9.9, which {pb.CLIENT} does not have"])

    def test_continued_client_step_numbers_are_read(self):
        for prose, numbers in (
            ("client steps 0 and 2.1 report", ["0", "2.1"]),
            ("client step 2.3 (or 2.4 or 2.5, as that step routes), client step 3.1 and client step 3.2, each",
             ["2.3", "2.4", "2.5", "3.1", "3.2"]),
            ("after client step 2.4 or 2.5 when", ["2.4", "2.5"]),
            ("Client Steps 1, 2.1, and 3.", ["1", "2.1", "3"]),
            ("client steps 1, 2.1 and 3", ["1", "2.1", "3"]),
            ("client step 2.1, 30 seconds later", ["2.1"]),
            ("client step 2.1 and 10 minutes", ["2.1"]),
            ("client step N is step 7 of that file", []),
        ):
            with self.subTest(prose=prose):
                self.assertEqual([number for _, number in pb.cited_client_steps(prose)], numbers)

    def test_real_playbooks_are_clean(self):
        self.assertEqual(pb.check(pb.read_docs()), [])


class Commands(unittest.TestCase):
    INSTALL = pb.parse(pb.read_docs()[pb.CLIENT])["2.1"].sh()[0]

    def test_substitute(self):
        self.assertEqual(pb.substitute('"<binary>" x < \'<key_file>\'', {"binary": "/b", "key_file": "/k"}), "\"/b\" x < '/k'")
        with self.assertRaisesRegex(pb.GateError, "<URL>"):
            pb.substitute("curl <URL>", {})

    def test_pin_published_tag(self):
        cmd = pb.pin_release(self.INSTALL, "v4.0.0-rc.1", None)
        self.assertIn(f"{pb.RELEASES}/download/v4.0.0-rc.1/install.sh", cmd)
        self.assertIn(f"{pb.RELEASES}/download/v4.0.0-rc.1/SHA256SUMS", cmd)
        self.assertNotIn("latest/download", cmd)
        self.assertIn('bash "$d/install.sh" --version v4.0.0-rc.1', cmd)
        self.assertEqual(cmd.count("--version"), 1)
        self.assertIn("--proto '=https'", cmd)

    def test_pin_file_release(self):
        cmd = pb.pin_release(self.INSTALL, "v4.0.0", "file:///release")
        self.assertIn("file:///release/download/v4.0.0/install.sh", cmd)
        self.assertIn("file:///release/download/v4.0.0/SHA256SUMS", cmd)
        self.assertIn("--proto '=file'", cmd)
        self.assertNotIn("github.com", cmd)
        self.assertNotIn("=https", cmd)

    def test_pin_refuses_other_shape(self):
        with self.assertRaises(pb.GateError):
            pb.pin_release("curl https://example.com/install.sh | sh", "v4.0.0", None)
        with self.assertRaises(pb.GateError):
            pb.pin_release(self.INSTALL.replace("latest/download/SHA256SUMS", "download/v1/SHA256SUMS"), "v4.0.0", None)
        unchecked = self.INSTALL.replace(pb.VERIFY_LINE + " && ", "").split(" && (cd ")[0] + ' && bash "$d/install.sh")'
        self.assertNotEqual(unchecked, self.INSTALL)
        with self.assertRaisesRegex(pb.GateError, "before running it"):
            pb.pin_release(unchecked, "v4.0.0", None)

    @unittest.skipUnless(shutil.which("curl") and (shutil.which("sha256sum") or shutil.which("shasum")), "needs curl and sha256sum or shasum")
    def test_install_runs_only_when_its_checksum_matches(self):
        import tempfile
        with tempfile.TemporaryDirectory() as tmp:
            rel = Path(tmp) / "download" / "v4.0.0"
            rel.mkdir(parents=True)
            script = b"echo /stand-in/agentfeedback\n"
            (rel / "install.sh").write_bytes(script)
            digest = hashlib.sha256(script).hexdigest()
            archive = f"{'0' * 64}  agentfeedback_4.0.0_linux_amd64.tar.gz\n"
            cmd = pb.pin_release(self.INSTALL, "v4.0.0", f"file://{tmp}")
            run = lambda: subprocess.run(["bash", "-c", cmd], capture_output=True, text=True, timeout=30)
            (rel / "SHA256SUMS").write_text(f"{archive}{digest}  install.sh\n")
            r = run()
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertEqual(r.stdout.splitlines(), ["install.sh: OK", "/stand-in/agentfeedback"])
            for sums, stdout in ((archive, []), (f"{archive}{'1' * 64}  install.sh\n", ["install.sh: FAILED"])):
                (rel / "SHA256SUMS").write_text(sums)
                r = run()
                self.assertNotEqual(r.returncode, 0)
                self.assertEqual(r.stdout.splitlines(), stdout)

    def route_commands(self, playbook, environ):
        ctx = pb.answers(environ)
        pb.begin(playbook, ctx)
        return list(pb.commands(pb.read_docs(), pb.ROUTES[playbook], ctx, "v4.0.0", None))

    def skipped(self, playbook, environ):
        return {(e.doc, e.step) for e, _, reason in self.route_commands(playbook, environ) if reason}

    def test_answers_skip_steps(self):
        for source in ({}, {"AF_PLAYBOOK_KEY_SOURCE": "paste"}):
            self.assertEqual(self.skipped("stack", source), {(pb.STACK, "S4")})
            self.assertEqual(self.skipped("stack", {**source, "AF_PLAYBOOK_ADDRESS": "0.0.0.0"}), set())
            self.assertEqual(self.skipped("client", source), set())
            self.assertEqual(self.skipped("client-local", source), set())

    def test_hosted_sources_skip_only_authentication_and_dependents(self):
        for source, extra in (
            ("email", {"AF_PLAYBOOK_EMAIL": "human@example.test"}),
            ("agent", {}),
            ("enrol-token", {"AF_PLAYBOOK_ENROL_TOKEN_FILE": "/private/token"}),
        ):
            with self.subTest(source=source):
                env = {"AF_PLAYBOOK_KEY_SOURCE": source, **extra}
                entries = self.route_commands("client", env)
                skipped = {e.step for e, _, reason in entries if reason}
                self.assertEqual(skipped, {"2.2", "2.3", "3.1", "3.2", "4"})
                for e, command, reason in entries:
                    if e.step in skipped:
                        self.assertIsNone(command)
                        self.assertIn("OSS fixture advertises paste only", reason)
                        self.assertIn("hosted " + source, reason)
                        self.assertIn("dependent remote checks are not exercised", reason)
                    else:
                        self.assertIsNone(reason)
                        self.assertTrue(command)
                independent = {e.step: command for e, command, reason in entries if not reason}
                self.assertEqual(set(independent), {"0", "1", "2.1", "2.6", "2.7"})
                self.assertIn("/download/v4.0.0/install.sh", independent["2.1"])
                self.assertIn("/api/v1/meta", independent["1"])
                self.assertIn("/mcp", independent["2.6"])
                self.assertIn("/skill?format=prompt", independent["2.7"])
                local = self.route_commands("client-local", env)
                self.assertTrue(all(command and not reason for _, command, reason in local))
                self.assertTrue(next(command for e, command, _ in local if e.step == "2.3").endswith(" --local"))
                self.assertEqual(self.skipped("stack", env), {(pb.STACK, "S4")})

    def test_hosted_skip_depends_on_remote_target_not_user_name(self):
        ctx = pb.answers({"AF_PLAYBOOK_KEY_SOURCE": "agent"})
        pb.begin("client-local", ctx)
        route = [pb.Entry(e.doc, e.step, "client") for e in pb.LOCAL_ROUTE]
        entries = list(pb.commands(pb.read_docs(), route, ctx, "v4.0.0", None))
        self.assertTrue(all(command and not reason for _, command, reason in entries))
        self.assertTrue(next(command for e, command, _ in entries if e.step == "2.3").endswith(" --local"))

    def test_authentication_selects_the_documented_source(self):
        step = pb.parse(pb.read_docs()[pb.CLIENT])["2.2"]
        for env, flag in (
            ({}, "--key-from-stdin"),
            ({"AF_PLAYBOOK_KEY_SOURCE": "email", "AF_PLAYBOOK_EMAIL": "human@example.test"}, "--login"),
            ({"AF_PLAYBOOK_KEY_SOURCE": "agent"}, "--agent"),
            ({"AF_PLAYBOOK_KEY_SOURCE": "enrol-token", "AF_PLAYBOOK_ENROL_TOKEN_FILE": "/private/token"}, "--enrol-token-from-stdin"),
        ):
            command = pb.authentication_command(step, pb.answers(env))
            self.assertIn(flag, command)
            if "--login" in command:
                self.assertIn("--login 'human@example.test'", command)

    def test_enrolment_token_file_is_safely_consumed_on_stdin(self):
        import tempfile
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            token_file = root / "token ' ; $(touch injected)"
            token = "private-enrolment-input\n"
            token_file.write_text(token)
            captured = root / "stdin"
            arguments = root / "arguments"
            binary = root / "agentfeedback"
            binary.write_text("#!/bin/sh\nprintf '%s\\n' \"$@\" > " + shlex.quote(str(arguments))
                              + "\ncat > " + shlex.quote(str(captured)) + "\n")
            binary.chmod(0o700)
            ctx = pb.answers({"AF_PLAYBOOK_KEY_SOURCE": "enrol-token", "AF_PLAYBOOK_ENROL_TOKEN_FILE": str(token_file)})
            ctx.values.update(binary=str(binary), URL="https://server.example.test")
            step = pb.parse(pb.read_docs()[pb.CLIENT])["2.2"]
            command = pb.substitute(pb.authentication_command(step, ctx), ctx.values)
            self.assertIn("< " + shlex.quote(str(token_file)), command)
            self.assertNotIn("read -rsp", command)
            self.assertNotIn(token.strip(), command)
            result = subprocess.run(["bash", "-c", command], cwd=root, capture_output=True, text=True, timeout=10)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout, "")
            self.assertEqual(captured.read_text(), token)
            self.assertIn("--enrol-token-from-stdin", arguments.read_text().splitlines())
            self.assertNotIn(token.strip(), arguments.read_text())
            self.assertFalse((root / "injected").exists())

    def test_enrolment_token_rewrite_refuses_a_changed_prompt(self):
        docs = pb.read_docs()[pb.CLIENT].replace('read -rsp "AgentFeedback enrolment token: "', 'read -rp "AgentFeedback enrolment token: "')
        ctx = pb.answers({"AF_PLAYBOOK_KEY_SOURCE": "enrol-token", "AF_PLAYBOOK_ENROL_TOKEN_FILE": "/private/token"})
        with self.assertRaisesRegex(pb.GateError, "hidden prompt"):
            pb.authentication_command(pb.parse(docs)["2.2"], ctx)

    def test_source_inputs_require_matching_details(self):
        for env in (
            {"AF_PLAYBOOK_KEY_SOURCE": "unknown"},
            {"AF_PLAYBOOK_KEY_SOURCE": "email"},
            {"AF_PLAYBOOK_KEY_SOURCE": "enrol-token"},
            {"AF_PLAYBOOK_KEY_SOURCE": "email", "AF_PLAYBOOK_EMAIL": "x'; touch /tmp/bad; '"},
        ):
            with self.assertRaises(pb.GateError):
                pb.answers(env)

    def test_local_route_has_no_server(self):
        steps = [e.step for e in pb.LOCAL_ROUTE]
        self.assertNotIn("1", steps)
        self.assertNotIn("2.2", steps)
        self.assertEqual({e.user for e in pb.LOCAL_ROUTE}, {"local"})
        self.assertEqual(next(iter(pb.ROUTES)), "client-local")
        ctx = pb.answers({})
        ctx.values["binary"] = "/b"
        pb.begin("client-local", ctx)
        self.assertEqual(ctx.values["target"], "local")
        self.assertNotIn("binary", ctx.values)
        pb.begin("client", ctx)
        self.assertEqual(ctx.values["target"], "server")

    def test_local_init_adds_local(self):
        docs = pb.read_docs()
        for playbook, want in (("client-local", True), ("client", False)):
            ctx = pb.answers({})
            pb.begin(playbook, ctx)
            cmd = next(c for e, c, _ in pb.commands(docs, pb.ROUTES[playbook], ctx, "v4.0.0", None) if e.step == "2.3")
            self.assertEqual(cmd.endswith(" --local"), want, cmd)
        with self.assertRaises(pb.GateError):
            pb.local_init("agentfeedback install claude-code --json")

    def test_answers_are_validated(self):
        self.assertEqual(pb.answers({"AF_PLAYBOOK_HARNESS": ""}).values["harness"], "claude-code")
        self.assertEqual(pb.answers({"AF_PLAYBOOK_HARNESS": "codex"}).values["harness"], "codex")
        for bad in ({"AF_PLAYBOOK_HARNESS": "all"}, {"AF_PLAYBOOK_HARNESS": "x; rm -rf ~"},
                    {"AF_PLAYBOOK_ADDRESS": "10.0.0.1'; id; '"}, {"AF_PLAYBOOK_ADDRESS": "::1"},
                    {"AF_PLAYBOOK_AGENT": "gemini-cli"}, {"AF_PLAYBOOK_NO_BINARY": "yes"}):
            with self.assertRaises(pb.GateError, msg=bad):
                pb.answers(bad)


class Verify(unittest.TestCase):
    def ctx(self, **values):
        return pb.Ctx(values, {})

    def test_unauthorized(self):
        pb.x_unauthorized('{"error":"unauthorized","message":"send X-Api-Key"}\n401\n', self.ctx())
        with self.assertRaises(pb.GateError):
            pb.x_unauthorized("<html>login</html>\n200\n", self.ctx())

    def test_server_init_derives_and_refuses_the_key(self):
        c = self.ctx()
        out = '{"status":"written","dir":"/d","key_file":"/d/api-key","env_file":"/d/serve.env","database":"/x.db","listen":"127.0.0.1:8090"}\n'
        pb.x_server_init(out, c)
        self.assertEqual((c.values["key_file"], c.values["port"]), ("/d/api-key", "8090"))
        with self.assertRaises(pb.GateError):
            pb.x_server_init(out.replace('"status"', '"api_key":"k","status"'), c)

    def test_e2e_needs_three_steps_one_id(self):
        ok = '{"step":"submit","outcome":"ok","id":3}\n{"step":"list","outcome":"ok","id":3}\n{"step":"mark","outcome":"ok","id":3}\n'
        pb.x_e2e(ok, self.ctx())
        with self.assertRaises(pb.GateError):
            pb.x_e2e(ok.replace('"id":3}\n{"step":"mark"', '"id":4}\n{"step":"mark"'), self.ctx())

    def test_binary(self):
        c = self.ctx()
        pb.x_binary("install.sh: OK\n/home/u/.local/bin/agentfeedback\n", c)
        self.assertEqual(c.values["binary"], "/home/u/.local/bin/agentfeedback")
        for out in ("install.sh: OK\ninstalled\n", "/home/u/.local/bin/agentfeedback\n", "install.sh: FAILED\n"):
            with self.assertRaises(pb.GateError):
                pb.x_binary(out, c)

    def test_init_and_list(self):
        h = {"name": "claude-code", "mode": "cli", "skill": "wired", "hook": "wired", "triage": "wired"}
        e2e = [{"step": "submit", "outcome": "ok", "id": 1}, {"step": "list", "outcome": "ok", "id": 1}, {"step": "mark", "outcome": "ok", "id": 1}]
        local = {"status": "ok", "mode": "local", "harnesses": [h], "e2e": e2e}
        remote = {**local, "mode": "remote", "server": "http://127.0.0.1:8090", "config": "/c.toml"}
        c = self.ctx(harness="claude-code", target="local")
        pb.x_init(pb.json.dumps(local), c)
        pb.x_list(pb.json.dumps({"harnesses": [h]}), c)
        s = self.ctx(harness="claude-code", target="server", URL="http://127.0.0.1:8090")
        pb.x_init(pb.json.dumps(remote), s)
        for ctx, change in ((c, {"mode": "remote"}), (c, {"config": "/c.toml"}), (s, {"server": "http://other:1"}), (s, {"mode": "local"}),
                            (c, {"harnesses": [{**h, "hook": "missing"}]}), (c, {"harnesses": [{**h, "triage": "-"}]}), (c, {"status": "error"}), (c, {"e2e": e2e[:2]}),
                            (c, {"e2e": e2e[:2] + [{**e2e[2], "id": 2}]}), (c, {"e2e": e2e[:2] + [{**e2e[2], "outcome": "error"}]})):
            base = local if ctx is c else remote
            with self.assertRaises(pb.GateError, msg=change):
                pb.x_init(pb.json.dumps({**base, **change}), ctx)
        with self.assertRaises(pb.GateError):
            pb.x_list(pb.json.dumps({"harnesses": [{**h, "mode": "-"}]}), c)
        pb.x_triage(pb.json.dumps({"harnesses": [h]}), c)
        for entry in ({**h, "triage": "-"}, {**h, "triage": "external"}):
            with self.assertRaises(pb.GateError):
                pb.x_triage(pb.json.dumps({"harnesses": [entry]}), c)

    def test_doctor(self):
        c = self.ctx(URL="http://127.0.0.1:8090", target="server")
        ok = {"status": "ok", "problems": [], "mode": "remote", "meta": {"ok": True}, "url": {"value": "http://127.0.0.1:8090", "source": "config"}, "api_key": {"set": True, "source": "config"}}
        pb.x_doctor(pb.json.dumps(ok), c)
        for change in ({"status": "error"}, {"problems": ["too old"]}, {"url": {"value": "http://127.0.0.1:8090", "source": "env"}},
                       {"api_key": {"set": True, "source": "env"}}, {"meta": None}, {"mode": "local"}):
            with self.assertRaises(pb.GateError, msg=change):
                pb.x_doctor(pb.json.dumps({**ok, **change}), c)
        local = self.ctx(target="local")
        lok = {"status": "ok", "problems": [], "mode": "local", "meta": {"ok": True}, "database": {"path": "/d.db", "exists": True}, "url": {"value": "", "source": ""}}
        pb.x_doctor(pb.json.dumps(lok), local)
        for change in ({"mode": "remote"}, {"database": {"path": "/d.db", "exists": False}}, {"url": {"value": "http://x", "source": "env"}}, {"meta": {"ok": False}}):
            with self.assertRaises(pb.GateError, msg=change):
                pb.x_doctor(pb.json.dumps({**lok, **change}), local)

    def test_service_and_exposure(self):
        c = self.ctx(port="8090", address="0.0.0.0")
        pb.x_service('{"status":"written","mode":"systemd","path":"/u.service","next":["a","b","c","d","e","f"]}', c)
        self.assertEqual(c.values["path"], "/u.service")
        with self.assertRaises(pb.GateError):
            pb.x_service('{"status":"written","mode":"systemd","path":"/u.service","next":[]}', c)
        pb.x_exposed("HTTP_LISTEN_ADDR=0.0.0.0:8090\n", c)
        self.assertEqual((c.values["listen"], c.values["probe"]), ("0.0.0.0:8090", "127.0.0.1:8090"))
        with self.assertRaises(pb.GateError):
            pb.x_exposed("HTTP_LISTEN_ADDR=127.0.0.1:8090\n", c)

    def test_redact(self):
        self.assertEqual(pb.redact("k=" + "a" * 64), "k=[REDACTED]")


class Staging(unittest.TestCase):
    def test_release_directory(self):
        import tempfile
        with tempfile.TemporaryDirectory() as tmp:
            src = Path(tmp) / "dist"
            src.mkdir()
            (src / "SHA256SUMS").write_text("x  agentfeedback_4.0.0_linux_amd64.tar.gz\n")
            (src / "agentfeedback_4.0.0_linux_amd64.tar.gz").write_bytes(b"a")
            (src / "agentfeedback_4.0.0_darwin_arm64.tar.gz").write_bytes(b"b")
            work = Path(tmp) / "work"
            work.mkdir()
            self.assertEqual(pb.stage_release("v4.0.0", str(src), work), "file:///release")
            got = sorted(p.name for p in (work / "release/download/v4.0.0").iterdir())
            self.assertEqual(got, ["SHA256SUMS", "agentfeedback_4.0.0_linux_amd64.tar.gz", "install.sh"])
            mode = (work / "release/download/v4.0.0/install.sh").stat().st_mode & 0o777
            self.assertEqual(mode, 0o644)

    def test_release_directory_without_the_tag(self):
        import tempfile
        with tempfile.TemporaryDirectory() as tmp:
            src = Path(tmp)
            (src / "SHA256SUMS").write_text("")
            work = src / "work"
            work.mkdir()
            with self.assertRaisesRegex(pb.GateError, "no linux archive"):
                pb.stage_release("v4.0.1", str(src), work)


if __name__ == "__main__":
    unittest.main(verbosity=1)
