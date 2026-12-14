"""Deterministic workflow checks. No model accounts or network required."""

import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(
    0, str(Path(__file__).resolve().parents[1] / "skills/cross-model/scripts")
)
import review
import benchmarks


class WorkflowTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        base = patch.object(review, "BASE", self.root)
        base.start()
        self.addCleanup(base.stop)

    def run_for(self, shortcut, **data):
        return review.prepare(
            "antigravity", shortcut, {"brief": "Check the public behavior.", **data}
        )["run"]

    def test_matching_and_defaults(self):
        for host in review.TOOLS:
            _, peers, _ = review.parse(host, "*plan")
            self.assertEqual({p["tool"] for p in peers}, set(review.TOOLS) - {host})
        _, peers, flags = review.parse("antigravity", r"\*plan sol xhigh claude table")
        self.assertEqual(
            [(p["family"], p["effort"]) for p in peers],
            [("sol", "xhigh"), ("opus", "high")],
        )
        self.assertEqual(flags, ["table"])
        for example in (
            "`*plan`",
            "please *review",
            "*review mystery",
            "*review discuss high",
            "*plan opus medium",
            "*plan antigravity",
            "*review table table",
        ):
            with self.subTest(example=example), self.assertRaises(ValueError):
                review.parse("antigravity", example)

    def test_explicit_plan_requests_normalize_before_preparation(self):
        expected = review.parse("codex", "*plan max discuss")
        for message in (
            "Run it with *plan max discuss",
            r"Run it with \*plan max discuss",
            r"Now actually \*plan max discuss it ",
            "Please use *plan max discuss.",
            "Can you *plan max discuss?",
            "Please *plan max discuss this.",
            "Could you run this using *plan max discuss?",
            "Now, run *plan max discuss please!",
            "```text\n*plan max discuss\n```",
            "```plaintext\r\n  \\*plan max discuss\r\n```",
            "  ```\n*plan max discuss\n```  ",
        ):
            with self.subTest(message=message):
                self.assertEqual(review.parse("codex", message), expected)
                job = review.prepare("codex", message, {"brief": "Synthetic plan"})
                self.assertEqual(job["peers"], expected[1])
                review.stage("finish", job["run"], {})

    def test_mentions_cannot_prepare_a_paid_plan(self):
        command = "*plan max discuss"
        request = "Run it with " + command
        for message in (
            "For example:\n" + request, "Do not " + request, "Explain " + request,
            "What does " + command + " mean?", "Run it with *review max discuss",
            "Run it with *plan", "`" + command + "`", '"' + request + '"',
            request + " table", request + " and push", request + "\n" + command,
            r"Run it with \\*plan max discuss", "> " + request,
            "```sh\n" + command + "\n```", "```\n" + command + "\n*cp\n```",
            "```\n" + command + "\n``` extra", "```text\n*review\n```",
        ):
            with self.subTest(message=message), self.assertRaises(ValueError):
                review.prepare("codex", message, {"brief": "Synthetic plan"})
        self.assertEqual(list(self.root.iterdir()), [])

    def test_max_routes_both_shortcuts_by_host(self):
        routes = {
            "codex": {"claude": "fable", "antigravity": "neon"},
            "claude": {"codex": "astra", "antigravity": "neon"},
            "antigravity": {"codex": "astra", "claude": "fable"},
        }
        for host, expected in routes.items():
            for mode in ("plan", "review"):
                for modifiers in ("max", "max discuss table", "table discuss max"):
                    shortcut = f"*{mode} {modifiers}"
                    with self.subTest(host=host, shortcut=shortcut):
                        parsed, peers, flags = review.parse(host, shortcut)
                        self.assertEqual(parsed, mode)
                        self.assertEqual(flags, modifiers.split())
                        self.assertEqual(len(peers), 2)
                        self.assertEqual(
                            {p["tool"]: p["family"] for p in peers}, expected
                        )
                        self.assertTrue(all(p["effort"] == "xhigh" for p in peers))
                        self.assertTrue(all(p["flagship"] for p in peers))
                        self.assertEqual(
                            review.parse(host, "\\" + shortcut), (parsed, peers, flags)
                        )
        for arguments in (
            "max max",
            "max auto",
            "auto max",
            "max fable",
            "claude xhigh max",
            "max high",
        ):
            with self.subTest(arguments=arguments), self.assertRaises(ValueError):
                review.parse("codex", "*review " + arguments)

    def test_claude_refreshes_on_first_use_after_24_hours(self):
        def page(model):
            return (
                "## Latest models\n| Claude API ID | `"
                + model
                + "` | `claude-opus-5-5` |\n"
                "## All models\n| Claude API ID | `claude-fable-99` |\n"
            )

        fable = {"tool": "claude", "family": "fable", "effort": "xhigh"}
        with (
            patch.object(review, "CACHE", self.root),
            patch.object(
                review,
                "fetch",
                side_effect=[
                    page("claude-fable-5-2"),
                    page("claude-fable-5-10"),
                    OSError("offline"),
                ],
            ) as fetch,
        ):
            self.assertEqual(review.resolve(fable, self.root), "claude-fable-5-2")
            self.assertEqual(
                review.resolve(dict(fable, family="opus"), self.root), "claude-opus-5-5"
            )
            path = self.root / "claude-review-catalog.json"
            old = time.time() - 86401
            os.utime(path, (old, old))
            self.assertEqual(review.resolve(fable, self.root), "claude-fable-5-10")
            self.assertEqual(
                review.resolve(dict(fable, pinned_model="claude-fable-5-2"), self.root),
                "claude-fable-5-2",
            )
            self.assertEqual(fetch.call_count, 2)
            os.utime(path, (old, old))
            reply = review.answer(fable, {}, "plan")
            self.assertIn("offline", reply["error"])
            self.assertNotIn("answer", reply)
            self.assertIn("claude-fable-5-10", json.loads(path.read_text()))

    def test_claude_rejects_obsolete_or_unrecognizable_catalog(self):
        fable = {"tool": "claude", "family": "fable", "effort": "xhigh"}
        for name, page, error in (
            (
                "obsolete",
                "## Latest models\n| Claude API ID | `claude-fable-5` |",
                "at or above 5.2",
            ),
            ("malformed", "other page", "missing its Claude API ID row"),
        ):
            with (
                self.subTest(name=name),
                patch.object(review, "CACHE", self.root / name),
                patch.object(review, "fetch", return_value=page),
                patch.object(review, "invoke") as invoke,
            ):
                reply = review.answer(fable, {}, "plan")
                self.assertIn(error, reply["error"])
                invoke.assert_not_called()

    def test_max_fable_requires_the_requested_serving_model(self):
        _, peers, _ = review.parse("codex", "*plan max discuss table")
        fable = next(peer for peer in peers if peer["tool"] == "claude")
        expected = "claude-fable-5-2"
        for reported in ("claude-fable-5", None, expected):
            with (
                self.subTest(reported=reported),
                patch.object(review, "catalog", return_value=[expected]),
                patch.object(
                    review, "invoke", return_value=("draft", reported)
                ) as call,
            ):
                reply = review.answer(fable, {"brief": "Fixture"}, "plan")
                self.assertEqual(call.call_args.args[-1], expected)
                call.assert_called_once()
                self.assertEqual("answer" in reply, reported == expected)

    def test_conflicting_claude_receipts_disqualify_the_answer(self):
        exact = "claude-fable-5-2"
        peer = dict(tool="claude", family="fable", effort="xhigh", pinned_model=exact)
        for used, success in [
            ({"claude-fable-5": {}, "claude-haiku-5-5": {}}, False),
            ({exact: {}, "claude-fable-5": {}}, False),
            ({exact: {}, "claude-haiku-5-5": {}}, True),
        ]:
            record = {"result": "draft", "model": exact, "modelUsage": used}
            with (
                self.subTest(used=used),
                patch.object(review, "captured", return_value=json.dumps(record)),
            ):
                reply = review.answer(peer, {}, "plan")
                self.assertEqual("answer" in reply, success)
                if not success:
                    self.assertIn("conflicting model IDs", reply["error"])

    def test_auto_respects_explicit_model_and_account_catalog(self):
        choice = {
            "family": "carbon",
            "evidence": "Synthetic same-release, same-effort comparison",
        }
        self.assertEqual(
            review.agy_model(
                ["gemini-4-neon-high", "gemini-4.1-neon-high", "gemini-4.2-neon-xhigh"],
                {"family": "neon", "effort": "high"},
            ),
            "gemini-4.1-neon-high",
        )
        with patch.object(review, "catalog", return_value=["gemini-4-carbon-high"]):
            r = review.prepare(
                "codex",
                "*plan antigravity auto",
                {"brief": "Fixture", "auto_choices": {"antigravity": choice}},
            )
            self.assertEqual(r["peers"][0]["family"], "carbon")
            r = review.prepare(
                "codex",
                "*plan neon auto",
                {"brief": "Fixture", "auto_choices": {"antigravity": choice}},
            )
            self.assertEqual(r["peers"][0]["family"], "neon")
        with patch.object(review, "catalog", return_value=["gemini-4-neon-high"]):
            r = review.prepare(
                "codex",
                "*plan antigravity auto",
                {"brief": "Fixture", "auto_choices": {"antigravity": choice}},
            )
            self.assertEqual(r["peers"][0]["family"], "neon")
            self.assertIn("unavailable", r["peers"][0]["selection"])
        with self.assertRaises(ValueError):
            review.prepare(
                "codex",
                "*plan",
                {"brief": "Fixture", "auto_choices": {"antigravity": choice}},
            )

    def test_benchmark_cache_retains_last_success(self):
        def read():
            return {"rows": [{"model": "sample", "value": 10}]}

        with patch.object(benchmarks, "CACHE", self.root):
            first = benchmarks.cached("sample", read, 100000)

            def fail():
                raise OSError("publisher offline")

            cached = benchmarks.cached("sample", fail, 100001)
            self.assertEqual(first, cached)
            stale = benchmarks.cached("sample", fail, 190000)
            self.assertEqual(stale["rows"], first["rows"])
            self.assertEqual(stale["fetched"], first["fetched"])
            self.assertIn("publisher offline", stale["error"])

    def test_snapshot(self):
        def git(*args):
            return (
                subprocess.check_output(["git", *args], cwd=self.root).decode().strip()
            )

        git("init", "-q")
        f = self.root / "caller.py"
        f.write_text("before\n")
        git("add", "caller.py")
        tree = git("write-tree")
        f.write_text("after")
        f.chmod(0o755)
        (self.root / "check.py").write_text("untracked test")
        packet = review.source_packet(self.root, ["caller.py", "check.py"], tree)
        self.assertEqual(
            packet["source"], {"caller.py": "after", "check.py": "untracked test"}
        )
        self.assertIn("No newline", packet["diff"])
        self.assertIn("new mode 100755", packet["diff"])
        self.assertIn("new file mode 100644", packet["diff"])
        self.assertNotIn("untracked test", packet["diff"])
        (self.root / "alias.py").symlink_to(f)
        (self.root / ".env").write_text("fixture_only")
        (self.root / "config.py").write_text('api_key = "syntheticlongfixturekey"')
        for name in ["alias.py", ".env", "config.py", "../caller.py"]:
            with self.subTest(name=name), self.assertRaises(ValueError):
                review.source_packet(self.root, [name], tree)
        f.unlink()
        self.assertIn(
            "deleted file mode",
            review.source_packet(self.root, ["caller.py"], tree)["diff"],
        )

    def test_package_source_includes_unchanged_caller_without_changing_diff(self):
        package = self.root / "app"
        package.mkdir()
        (package / "lookup.py").write_text("original\n")
        (package / "caller.py").write_text("unchanged caller\n")
        subprocess.run(["git", "init", "-q"], cwd=self.root, check=True)
        subprocess.run(["git", "add", "app"], cwd=self.root, check=True)
        tree = subprocess.check_output(
            ["git", "write-tree"], cwd=self.root, text=True
        ).strip()
        (package / "lookup.py").write_text("new\n")
        packet = review.source_packet(self.root, ["app/lookup.py"], tree, ["app"])
        self.assertEqual(set(packet["source"]), {"app/lookup.py", "app/caller.py"})
        self.assertNotIn("caller.py", packet["diff"])
        self.assertIn("+new", packet["diff"])
        (package / "caller.py").write_text("changed caller\n")
        packet = review.source_packet(self.root, ["app/lookup.py"], tree, ["app"])
        self.assertIn("+changed caller", packet["diff"])
        subprocess.run(["git", "rm", "-fq", "app/caller.py"], cwd=self.root, check=True)
        packet = review.source_packet(self.root, ["app/lookup.py"], tree, ["app"])
        self.assertIn("-unchanged caller", packet["diff"])
        self.assertNotIn("app/caller.py", packet["source"])

    def test_added_file_is_transmitted_once_by_each_adapter(self):
        marker = "distinctive source body"
        material = {
            "brief": "review",
            "source": {"app/new.py": marker},
            "diff": "new file mode 100644",
        }
        for tool, family in review.TOOLS.items():

            def inspect(peer, cwd, prompt, model):
                file = cwd / "app/new.py"
                on_disk = file.read_text().count(marker) if file.is_file() else 0
                self.assertEqual(on_disk + prompt.count(marker), 1)
                self.assertEqual(file.is_file(), tool == "codex")
                self.assertIn("app/new.py", prompt)
                return "ok", model

            with (
                self.subTest(tool=tool),
                patch.object(review, "invoke", side_effect=inspect),
            ):
                peer = dict(
                    tool=tool, family=family, effort="high", pinned_model="fixture"
                )
                self.assertEqual(
                    review.answer(peer, material, "review")["answer"], "ok"
                )

    def test_plain_partial_results_and_separate_host_draft(self):
        run = self.run_for("*plan")
        seen = []

        def fake(peer, evidence, instruction):
            self.assertTrue((Path(run) / "host.json").is_file())
            self.assertNotIn("host-only", json.dumps(evidence) + instruction)
            seen.append((peer["family"], review.digest(review.dump(evidence))))
            return {
                **peer,
                **(
                    {"answer": "peer-only"}
                    if peer["family"] == "astra"
                    else {"error": "fixture unavailable"}
                ),
            }

        with patch.object(review, "answer", side_effect=fake):
            result = review.stage("first", run, {"host_draft": "host-only"})
            self.assertEqual(len(set(h for _, h in seen)), 1)
            self.assertEqual(len(result["peers"]), 2)
            self.assertEqual(len([a for a in result["peers"] if "answer" in a]), 1)
            for phase in ("score", "discuss"):
                with self.assertRaises(ValueError):
                    review.stage(phase, run, {})
            self.assertEqual(len(seen), 2)

    def test_same_questions_and_observations_with_partial_or_single_peer(self):
        checks = [{"name": "test_offsets", "result": "pass", "covers": "Local offsets"}]
        for mode in ("plan", "review"):
            prompts = []
            for selector, missing in (("", False), (" codex", False), ("", True)):
                with self.subTest(mode=mode, selector=selector, missing=missing):
                    prepared = review.prepare(
                        "antigravity",
                        f"*{mode}{selector}",
                        {
                            "brief": "Honor local offsets and UTC conversion.",
                            "artifact": "Clock change",
                            "checks": checks,
                        },
                    )
                    run = prepared["run"]

                    def reply(peer, evidence, instruction):
                        self.assertEqual(evidence["checks"], checks)
                        self.assertIn(prepared["guidance"], instruction)
                        self.assertNotIn("private host conclusion", instruction)
                        prompts.append(instruction)
                        if missing and peer["tool"] == "claude":
                            return {**peer, "error": "timeout"}
                        return {
                            **peer,
                            "answer": "Check UTC conversion at the boundary.",
                        }

                    with patch.object(review, "answer", side_effect=reply) as ask:
                        result = review.stage(
                            "first", run, {"host_draft": "private host conclusion"}
                        )
                        self.assertEqual(ask.call_count, 1 if selector else 2)
                    self.assertEqual(result["packet_sha256"], prepared["packet_sha256"])
                    self.assertEqual(
                        sum("error" in p for p in result["peers"]), int(missing)
                    )
                    review.stage("finish", run, {})
            self.assertEqual(len(set(prompts)), 1)
            self.assertIn("tests actually assert", prompts[0])
            self.assertIn(
                "acceptance case" if mode == "plan" else "severity", prompts[0]
            )

    def test_shared_skill_defers_requested_edits_until_after_review(self):
        skill = (Path(review.__file__).resolve().parents[1] / "SKILL.md").read_text()
        review_steps, implementation = skill.split(
            "**Apply requested fixes after review.**"
        )
        self.assertLess(
            review_steps.index("Keep the project read-only"),
            review_steps.index("discuss --run"),
        )
        self.assertLess(
            review_steps.index("discuss --run"), review_steps.index("score --run")
        )
        self.assertNotIn("before the edit", review_steps)
        self.assertIn("Only if the user requested implementation", implementation)
        self.assertIn("rerun the focused check and baseline tests", implementation)

    def test_first_prompt_is_frozen_before_drafting_and_reused_on_retry(self):
        for mode in ("plan", "review"):
            with self.subTest(mode=mode):
                with patch.object(
                    review, "draft_guidance", return_value="Frozen questions"
                ):
                    run = self.run_for(f"*{mode}", artifact="clock")
                calls = []

                def reply(peer, evidence, instruction):
                    calls.append(instruction)
                    if peer["tool"] == "claude" and len(calls) <= 2:
                        return {**peer, "error": "timeout"}
                    return {**peer, "answer": "clock"}

                host = {"host_draft": "original"}
                with patch.object(review, "answer", side_effect=reply):
                    first = review.stage("first", run, host)
                    with patch.object(
                        review, "first_prompt", return_value="Changed questions"
                    ):
                        retried = review.stage("first", run, host)
                self.assertEqual(first["packet_sha256"], retried["packet_sha256"])
                self.assertEqual(len(calls), 3)
                self.assertEqual(len(set(calls)), 1)
                self.assertIn("Frozen questions", calls[0])
                self.assertTrue(all("answer" in peer for peer in retried["peers"]))

    def test_legacy_run_keeps_the_original_questions_on_retry(self):
        run = self.run_for("*plan")
        path = Path(run) / "state.json"
        state = review.load(path)
        state.pop("first_prompt", None)
        path.write_text(json.dumps(state))
        original = "Propose a concrete plan. Omit author, model, provider and role labels from your draft."
        with patch.object(review, "answer", return_value={"answer": "ok"}) as ask:
            review.stage("first", run, {"host_draft": "old"})
            self.assertEqual(
                [call.args[2] for call in ask.call_args_list], [original, original]
            )

    def test_parameterized_checks_and_comparisons_reach_reviewers(self):
        checks = [
            {
                "name": "Clock::test_offsets[fold-1]",
                "result": "pass",
                "covers": "Read/write and pass/fail for binary I/O.",
            },
            {
                "name": "test_rate[5, 7]",
                "result": "fail",
                "covers": "n == 0, x != 0, rate >= 15 and y <= 7",
            },
        ]
        run = self.run_for("*review codex", artifact="clock", checks=checks)
        with (
            patch.object(review, "resolve", return_value="fixture"),
            patch.object(
                review, "invoke", return_value=("checked", "fixture")
            ) as invoke,
        ):
            review.stage("first", run, {"host_draft": "clock"})
            prompt = invoke.call_args.args[2]
            packet = json.loads(prompt.split("\nFROZEN MATERIAL\n")[1])
            self.assertEqual(packet["checks"], checks)

    def test_check_summaries_reject_logs_paths_and_secrets_before_dispatch(self):
        check = {"name": "test_offsets", "result": "fail", "covers": "UTC conversion"}
        for bad in (
            None,
            [None],
            [check] * 6,
            [{**check, "log": "raw"}],
            [{**check, "result": "suggested"}],
            [{**check, "name": "/tmp/tests"}],
            [{**check, "covers": "first line\nraw output"}],
            [{**check, "covers": "path /Users/example"}],
            [{**check, "covers": "TOKEN=value"}],
            [{**check, "covers": "var = value"}],
            [{**check, "covers": "x=I/O=y"}],
            [{**check, "covers": "at ~/private"}],
            [{**check, "covers": "in ../secret"}],
            [{**check, "covers": "src/private/file"}],
            [{**check, "covers": "src/private.py"}],
            [{**check, "covers": "src/my-file.py"}],
            [{**check, "covers": "src/foo-bar/baz"}],
            [{**check, "covers": "private/config"}],
            [{**check, "covers": "read/write.py"}],
            [{**check, "covers": "src/read/write"}],
            [{**check, "covers": r"C:\Users\example"}],
            [{**check, "covers": "ghp_" + "x" * 30}],
            [{**check, "covers": "x" * 241}],
        ):
            with self.subTest(checks=bad), self.assertRaises(ValueError):
                self.run_for("*review", artifact="clock", checks=bad)
        self.assertEqual(list(self.root.iterdir()), [])

    def test_check_credentials_blocked_before_creating_or_resuming_a_run(self):
        check = {"name": "test_clock", "result": "pass", "covers": "Clock offsets"}
        token = "fixture-" + "x" * 20
        for field, value in (
            ("name", "access_token:" + token),
            ("covers", "access_token: " + token),
            ("covers", "Authorization: Bearer " + token),
            ("covers", "Bearer " + token),
            ("covers", "api-key: " + token),
        ):
            with self.subTest(field=field, label=value[:5]):
                bad = [{**check, field: value}]
                with self.assertRaisesRegex(ValueError, "credential"):
                    self.run_for("*review", artifact="clock", checks=bad)
                self.assertEqual(list(self.root.iterdir()), [])
                run = self.run_for("*review", artifact="clock")
                path = Path(run) / "state.json"
                saved = review.load(path)
                saved["evidence"]["checks"] = bad
                path.write_text(json.dumps(saved))
                with patch.object(review, "answer") as ask:
                    with self.assertRaisesRegex(ValueError, "credential"):
                        review.stage("first", run, {"host_draft": "clock"})
                    ask.assert_not_called()
                review.stage("finish", run, {})

        with self.assertRaisesRegex(ValueError, "credential"):
            self.run_for("*review", artifact="Authorization: Bearer " + token)
        review.screen_material('api_key = os.environ.get("SERVICE_TOKEN")')
        review.screen_material("secret: Optional[Token]")

    def test_authentication_prose_and_short_authorization_headers(self):
        for phrase in (
            "Bearer authentication.",
            "Use bearer authorization for uploads",
            "Bearer verification",
            "Bearer authentication",
        ):
            review.screen_material(phrase)
        for value in (
            "Authorization: Basic " + "a" * 8,
            "Authorization: Bearer " + "a" * 8,
            "Bearer " + "x" * 24,
            "Bearer " + "xy.z" * 5,
            "Bearer " + "1" * 12,
            "Bearer " + "fixture-" + "x" * 15,
        ):
            with self.assertRaisesRegex(ValueError, "credential"):
                review.screen_material(value)

    def test_raw_credentials_blocked_before_sharing(self):
        quoted = json.dumps({"api_key": "fixture-" + "x" * 20})
        for fields in (
            {"brief": quoted},
            {"artifact": quoted},
            {"rubric": {quoted: 100}},
        ):
            with (
                self.subTest(fields=fields),
                self.assertRaisesRegex(ValueError, "credential"),
            ):
                self.run_for(
                    "*review table",
                    **({"artifact": "work", "rubric": {"scope": 100}} | fields),
                )
        with self.assertRaisesRegex(ValueError, "credential"):
            review.validate_scoring_material(
                {"brief": "goal"}, {"scope": 100}, [("peer", quoted)]
            )
        run = self.run_for("*plan discuss")
        with patch.object(review, "responses", return_value=[]) as calls:
            review.stage("first", run, {"host_draft": "private"})
            with self.assertRaisesRegex(ValueError, "credential"):
                review.stage("discuss", run, {"claim": quoted})
            self.assertEqual(calls.call_count, 1)
            self.assertFalse((Path(run) / "dispute.json").exists())
        for name in ("app/credentials.py", "src/private-key/data.py"):
            with self.assertRaisesRegex(ValueError, "Excluded path"):
                review.inspect_path(self.root, name)

    def test_both_tables_rank_then_rescore_the_frozen_plans(self):
        rubric = {"scope": 75, "cost": 25}
        checks = [{"name": "test_lookup", "result": "fail", "covers": "Empty key"}]
        for mode, preset in (
            ("plan", ""),
            ("review", ""),
            ("plan", "max "),
            ("review", "max "),
        ):
            claude_family = "fable" if preset else "opus"
            with self.subTest(mode=mode, preset=preset):
                run = self.run_for(
                    f"*{mode} {preset}discuss table",
                    artifact="frozen work",
                    rubric=rubric,
                    checks=checks,
                )
                plans = {
                    "antigravity": "verify callers",
                    "astra": "exercise the public API",
                    claude_family: "test timeouts",
                }
                combined = "Exercise the public API and test timeouts."
                calls = []

                def fake(peer, evidence, instruction):
                    name = peer["family"]
                    self.assertEqual(peer["effort"], "xhigh" if preset else "high")
                    calls.append(name)
                    self.assertEqual(evidence["artifact"], "frozen work")
                    self.assertEqual(evidence["checks"], checks)
                    model = name + "-fixture"
                    if " Plans: " not in instruction:
                        self.assertNotIn(
                            plans["antigravity"], instruction + review.dump(evidence)
                        )
                        if "disputed claim" in instruction:
                            return {**peer, "answer": "Check the public behavior."}
                        if mode == "review":
                            self.assertIn('"plan"', instruction)
                            # Deliberately give the weakest plan author the highest work rating.
                            work_scores = dict.fromkeys(
                                rubric, 99 if name == claude_family else 30
                            )
                            answer = json.dumps(
                                {
                                    "findings": "private findings",
                                    "scores": work_scores,
                                    "plan": plans[name],
                                }
                            )
                        else:
                            self.assertNotIn('"scores"', instruction)
                            answer = plans[name]
                        return {**peer, "reported_model": model, "answer": answer}
                    self.assertEqual(peer["pinned_model"], model)
                    self.assertNotIn(
                        "private findings", instruction + review.dump(evidence)
                    )
                    labels = json.loads(instruction.split(" Plans: ")[1])
                    self.assertEqual(
                        set(labels), {str(i + 1) for i in range(len(labels))}
                    )
                    expected = set(plans.values())
                    if (Path(run) / "rank.json").exists():
                        expected.add(combined)
                    self.assertEqual(set(labels.values()), expected)
                    values = {
                        plans["antigravity"]: 70,
                        plans["astra"]: 95,
                        plans[claude_family]: 50,
                        combined: 60,
                    }
                    # Final results must come from fresh ballots even for the originals.
                    if combined in expected:
                        values[plans["astra"]] = 90
                    scores = {
                        i: {"scope": values[body], "cost": 50}
                        for i, body in labels.items()
                    }
                    return {
                        **peer,
                        "requested_model": model,
                        "reported_model": model,
                        "answer": json.dumps(scores),
                    }

                with patch.object(review, "answer", side_effect=fake):
                    host = {"host_draft": plans["antigravity"]}
                    if mode == "review":
                        host.update(
                            host_draft="private findings",
                            host_plan=plans["antigravity"],
                            scores=dict.fromkeys(rubric, 70),
                        )
                        with self.assertRaisesRegex(ValueError, "host_plan"):
                            review.stage(
                                "first",
                                run,
                                {
                                    "host_draft": "work",
                                    "scores": dict.fromkeys(rubric, 70),
                                },
                            )
                    first = review.stage("first", run, host)
                    with self.assertRaisesRegex(ValueError, "frozen rubric"):
                        review.stage("rank", run, {"rubric": {"scope": 25, "cost": 75}})
                    self.assertFalse((Path(run) / "rank-request.json").exists())
                    if mode == "review":
                        self.assertEqual(first["host_weighted"], 70)
                        self.assertEqual(first["peers"][1]["weighted"], 99)
                    with self.assertRaisesRegex(ValueError, "Rank the original"):
                        review.stage("score", run, {"combined": combined})
                    review.stage(
                        "discuss",
                        run,
                        {"claim": "Does verification cover the public API?"},
                    )
                    rank = review.stage("rank", run, {})
                    self.assertEqual(rank["leaders"], ["astra"])
                    self.assertEqual(rank, review.stage("rank", run, {}))
                    with self.assertRaises(ValueError):
                        review.stage("discuss", run, {"claim": "after ranking"})
                    with self.assertRaisesRegex(ValueError, "highest-ranked"):
                        review.stage(
                            "score", run, {"base": claude_family, "combined": combined}
                        )
                    with self.assertRaisesRegex(ValueError, "frozen rubric"):
                        review.stage(
                            "score",
                            run,
                            {"combined": combined, "rubric": {"other": 100}},
                        )
                    data = {"base": "astra", "combined": combined}
                    final = review.stage("score", run, data)
                    self.assertEqual(final["base"], "astra")
                    self.assertEqual(
                        [r["plan"] for r in final["rows"]], [*plans, "combined"]
                    )
                    self.assertEqual(
                        [r["average"] for r in final["rows"]], [65, 80, 50, 57.5]
                    )
                    self.assertEqual(
                        final["rows"][-1]["scores"], {"scope": 60, "cost": 50}
                    )
                    self.assertEqual(final, review.stage("score", run, data))
                    with self.assertRaisesRegex(ValueError, "already frozen"):
                        review.stage("score", run, {"combined": "different"})
                    self.assertEqual(len(calls), 8)
                review.stage("finish", run, {})
                self.assertFalse(Path(run).exists())

    def test_ranking_partial_panel_ties_and_missing_ballots(self):
        rubric = {"scope": 100}
        for valid in (True, False):
            with self.subTest(valid=valid):
                run = self.run_for("*plan table", rubric=rubric)
                seen = []

                def fake(peer, evidence, instruction):
                    name = peer["family"]
                    model = name + "-model"
                    if " Plans: " not in instruction:
                        return {
                            **peer,
                            "requested_model": model,
                            "answer": name + " original",
                        }
                    seen.append(name)
                    labels = json.loads(instruction.split(" Plans: ")[1])
                    answer = (
                        {i: {"scope": 0} for i in labels}
                        if valid and name == "astra"
                        else {}
                    )
                    if len(labels) == 4:
                        return {**peer, "error": "unavailable in final round"}
                    return {
                        **peer,
                        "reported_model": model,
                        "answer": json.dumps(answer),
                    }

                with patch.object(review, "answer", side_effect=fake):
                    review.stage("first", run, {"host_draft": "host original"})
                    rank = review.stage("rank", run, {"rubric": rubric})
                    if not valid:
                        self.assertEqual(rank["leaders"], [])
                        with self.assertRaisesRegex(ValueError, "No valid ranking"):
                            review.stage("score", run, {"combined": "plan"})
                        continue
                    self.assertEqual(rank["leaders"], ["antigravity", "astra", "opus"])
                    with self.assertRaisesRegex(ValueError, "when tied"):
                        review.stage("score", run, {"combined": "plan"})
                    result = review.stage(
                        "score", run, {"base": "opus", "combined": "plan"}
                    )
                    self.assertCountEqual(seen, ["astra", "opus", "astra"])
                    self.assertEqual(len(result["judges"]), 1)
                    self.assertTrue(all(r["average"] is None for r in result["rows"]))

    def test_pinned_judge_cannot_switch_models_or_abort_other_ballots(self):
        peer = {
            "tool": "claude",
            "family": "opus",
            "effort": "high",
            "pinned_model": "opus-v1",
        }
        for reply, error in [
            (("answer", "opus-v2"), "CLI reported opus-v2"),
            (ValueError("model not found"), "model not found"),
            (TypeError("unexpected CLI record"), "Malformed claude CLI response"),
        ]:
            with self.subTest(error=error), patch.object(review, "invoke") as invoke:
                if isinstance(reply, Exception):
                    invoke.side_effect = reply
                else:
                    invoke.return_value = reply
                result = review.answer(peer, {}, "score")
                self.assertIn(error, result["error"])
                self.assertNotIn("answer", result)
                invoke.assert_called_once()

    def test_review_with_a_missing_plan_keeps_the_work_rating(self):
        rubric = {"coverage": 100}
        run = self.run_for(
            "*review codex table", artifact="original work", rubric=rubric
        )

        def peer_reply(peer, evidence, prompt):
            if " Plans: " in prompt:
                plans = json.loads(prompt.split(" Plans: ")[1])
                self.assertEqual(plans, {"1": "host remediation"})
                return {
                    **peer,
                    "requested_model": "fixture",
                    "answer": json.dumps({"1": {"coverage": 60}}),
                }
            return {
                **peer,
                "requested_model": "fixture",
                "answer": json.dumps(
                    {"findings": "inspection only", "scores": {"coverage": 88}}
                ),
            }

        with patch.object(review, "answer", side_effect=peer_reply):
            first = review.stage(
                "first",
                run,
                {
                    "host_draft": "inspection",
                    "scores": {"coverage": 90},
                    "host_plan": "host remediation",
                },
            )
            self.assertIn("plan_error", first["peers"][0])
            self.assertEqual(first["peers"][0]["weighted"], 88)
            self.assertEqual(review.stage("rank", run, {})["leaders"], ["antigravity"])

    def test_single_codex_judges_plans_after_invalid_work_score(self):
        run = self.run_for(
            "*review codex table", artifact="work", rubric={"coverage": 100}
        )
        host = {
            "host_draft": "finding",
            "host_plan": "host plan",
            "scores": {"coverage": 80},
        }
        codex = {
            "tool": "codex",
            "family": "astra",
            "effort": "high",
            "reported_model": "astra-fixture",
        }
        ballots = [
            {"findings": "finding", "plan": "peer plan", "scores": {"coverage": 101}},
            {"1": {"coverage": 70}, "2": {"coverage": 101}},
            {"1": {"coverage": 70}, "2": {"coverage": 70}},
            {str(i): {"coverage": 75} for i in (1, 2, 3)},
        ]
        replies = [{**codex, "answer": json.dumps(ballot)} for ballot in ballots]
        with patch.object(review, "answer", side_effect=replies) as ask:
            first = review.stage("first", run, host)
            self.assertIn("score_error", first["peers"][0])
            self.assertNotIn("weighted", first["peers"][0])

            invalid = review.stage("rank", run, {})
            self.assertEqual(ask.call_count, 2)
            self.assertEqual(invalid["leaders"], [])
            self.assertTrue(
                all(
                    not row["judges"] and row["average"] is None
                    for row in invalid["rows"]
                )
            )
            with self.assertRaisesRegex(ValueError, "No valid ranking"):
                review.stage("score", run, {"combined": "combined plan"})

            valid = review.stage("rank", run, {})
            self.assertCountEqual(valid["leaders"], ["antigravity", "astra"])
            for row in valid["rows"]:
                self.assertEqual(list(row["judges"]), ["astra"])
                self.assertEqual(row["average"], 70)
            final = review.stage(
                "score", run, {"base": "astra", "combined": "combined plan"}
            )
            self.assertEqual(final["rows"][-1]["average"], 75)
            self.assertEqual(ask.call_count, 4)
            for call in ask.call_args_list[1:]:
                self.assertEqual(call.args[0]["tool"], "codex")
                self.assertEqual(call.args[0]["pinned_model"], "astra-fixture")

    def test_valid_peer_plan_stays_on_ballots_after_failed_score_retry(self):
        rubric = {"coverage": 100}
        run = self.run_for("*review table", artifact="work", rubric=rubric)
        host = {
            "host_draft": "finding",
            "host_plan": "host plan",
            "scores": {"coverage": 80},
        }

        def reply(peer, evidence, prompt):
            family = peer["family"]
            if " Plans: " in prompt:
                self.assertEqual(family, "opus")
                plans = json.loads(prompt.split(" Plans: ")[1])
                self.assertIn("astra plan", plans.values())
                body = {label: {"coverage": 70} for label in plans}
            elif "For this retry" in prompt:
                return {**peer, "error": "timeout"}
            else:
                body = {
                    "findings": "independent finding",
                    "plan": family + " plan",
                    "scores": {"coverage": 110 if family == "astra" else 80},
                }
            return {
                **peer,
                "requested_model": family + "-fixture",
                "answer": json.dumps(body),
            }

        with patch.object(review, "answer", side_effect=reply):
            review.stage("first", run, host)
            first = review.stage("first", run, host)
            partial = next(p for p in first["peers"] if p["family"] == "astra")
            self.assertEqual(partial["plan"], "astra plan")
            self.assertEqual(partial["retry_error"], "timeout")
            self.assertNotIn("weighted", partial)
            ranked = review.stage("rank", run, {})
            self.assertCountEqual(ranked["leaders"], ["antigravity", "astra", "opus"])
            scored = review.stage(
                "score", run, {"base": "astra", "combined": "combined plan"}
            )
            self.assertEqual(
                [r["plan"] for r in scored["rows"]],
                ["antigravity", "astra", "opus", "combined"],
            )
            self.assertTrue(all(list(r["judges"]) == ["opus"] for r in scored["rows"]))

    def test_tables_require_a_rubric_before_first_draft(self):
        rubric = {"accuracy": 75, "cost": 25}
        for mode in ("plan", "review"):
            with self.subTest(mode=mode), patch.object(review, "answer") as ask:
                shortcut = f"*{mode} codex table"
                with self.assertRaises(ValueError):
                    self.run_for(shortcut, artifact="work")
                run = Path(self.run_for(shortcut, artifact="work", rubric=rubric))
                state = review.load(run / "state.json")
                self.assertEqual(state["evidence"]["rubric"], rubric)
                first = {
                    "host_draft": "draft",
                    "host_plan": "plan",
                    "scores": {"accuracy": 60, "cost": 75},
                }
                for other in ({"speed": 100}, {"accuracy": 25, "cost": 75}):
                    with self.assertRaisesRegex(ValueError, "frozen rubric"):
                        review.stage("first", run, {**first, "rubric": other})
                self.assertFalse((run / "host.json").exists())
                # A run prepared by the old workflow cannot introduce weights after drafting.
                del state["evidence"]["rubric"]
                (run / "state.json").write_text(json.dumps(state))
                for phase, data in (("first", first), ("rank", {"rubric": rubric})):
                    with self.assertRaisesRegex(ValueError, "prepare|fresh"):
                        review.stage(phase, run, data)
                ask.assert_not_called()
                review.stage("finish", run, {})

    def test_review_preserves_partial_results_on_retry_and_restart(self):
        rubric = {"coverage": 100}
        host = {
            "host_draft": "initial",
            "host_plan": "host plan",
            "scores": {"coverage": 80},
        }
        original = {"findings": "The original finding", "scores": {"coverage": 0}}
        peer = {
            "family": "astra",
            "requested_model": "fixture",
            "reported_model": "fixture",
        }
        for legacy in (False, True):
            with self.subTest(legacy=legacy):
                run = Path(
                    self.run_for("*review codex table", artifact="work", rubric=rubric)
                )
                replies = [
                    {**peer, "answer": json.dumps(original)},
                    {**peer, "error": "timeout"},
                    {**peer, "answer": "malformed JSON"},
                    {
                        **peer,
                        "answer": json.dumps(
                            {
                                "plan": "Retest the caller",
                                "findings": "revised",
                                "scores": {"coverage": 99},
                            }
                        ),
                    },
                ]
                with patch.object(review, "answer", side_effect=replies) as ask:
                    review.stage("first", run, host)
                    if legacy:
                        # The old runner persisted useful partials only in first.json.
                        (run / "reply-first-0.json").unlink(missing_ok=True)
                        review.save_atomic(
                            run / "first.json",
                            {
                                "peers": [
                                    {
                                        **replies[0],
                                        "scores": original["scores"],
                                        "weighted": 0,
                                        "plan_error": "Missing plan",
                                    }
                                ]
                            },
                        )
                    else:
                        # Simulate interruption before the aggregate was written.
                        (run / "first.json").unlink()
                    for error in ("timeout", "JSON"):
                        result = review.stage("first", run, host)["peers"][0]
                        self.assertEqual(result["findings"], original["findings"])
                        self.assertEqual(result["scores"], original["scores"])
                        self.assertEqual(result["weighted"], 0)
                        self.assertIn("plan_error", result)
                        self.assertIn(error, result["retry_error"])
                        self.assertEqual(
                            ask.call_args.args[0]["pinned_model"], "fixture"
                        )
                        self.assertIn(
                            "missing JSON fields: plan.", ask.call_args.args[2]
                        )
                        self.assertEqual(
                            review.load(run / "first.json")["peers"][0], result
                        )
                    result = review.stage("first", run, host)["peers"][0]
                    self.assertEqual(result["plan"], "Retest the caller")
                    self.assertEqual(result["findings"], original["findings"])
                    self.assertEqual(result["weighted"], 0)
                    self.assertNotIn("retry_error", result)
                    self.assertNotIn("plan_error", result)
                    self.assertEqual(
                        review.stage("first", run, host)["peers"][0], result
                    )
                    self.assertEqual(ask.call_count, 4)
                review.stage("finish", run, {})

    def test_adapters_separate_requested_from_reported_models(self):
        cases = [
            (
                "codex",
                [
                    {"type": "item.completed", "item": {"text": "model: claimed"}},
                    {"type": "turn.completed", "usage": {}},
                ],
                None,
            ),
            (
                "codex",
                [{"type": "turn.completed", "model": "reported-version"}],
                "reported-version",
            ),
            (
                "claude",
                [{"result": "ok", "modelUsage": {"reported-version": {}}}],
                "reported-version",
            ),
            (
                "claude",
                [{"result": "ok", "modelUsage": {"opus-a": {}, "opus-b": {}}}],
                None,
            ),
            (
                "antigravity",
                [
                    {"event": "init", "init": {"model": "initial"}},
                    {
                        "event": "result",
                        "result": {
                            "status": "SUCCESS",
                            "response": "ok",
                            "model": "reported-version",
                        },
                    },
                ],
                "reported-version",
            ),
        ]
        for tool, events, reported in cases:

            def capture(args, cwd, prompt, timeout=480):
                if tool == "codex":
                    Path(args[args.index("-o") + 1]).write_text("ok")
                return "\n".join(json.dumps(e) for e in events)

            with (
                self.subTest(tool=tool, reported=reported),
                patch.object(review, "captured", side_effect=capture),
                patch.object(review, "resolve", return_value="requested-version"),
            ):
                r = review.answer(
                    {"tool": tool, "family": review.TOOLS[tool], "effort": "high"},
                    {},
                    "fixture",
                )
                self.assertEqual(r["requested_model"], "requested-version")
                self.assertEqual(r["reported_model"], reported)
                self.assertEqual(r["answer"], "ok")

    def test_malformed_cli_records_are_peer_failures(self):
        for tool, family in review.TOOLS.items():
            with (
                self.subTest(tool=tool),
                patch.object(review, "captured", return_value="{malformed"),
                patch.object(review, "resolve", return_value="requested"),
            ):
                r = review.answer(
                    {"tool": tool, "family": family, "effort": "high"}, {}, "fixture"
                )
                self.assertIn("error", r)
                self.assertNotIn("answer", r)

    def test_interrupted_stages_reuse_completed_peers_and_ballot_ids(self):
        for target in ("first", "discuss", "rank", "score"):
            with self.subTest(stage=target):
                run = Path(self.run_for("*plan discuss table", rubric={"scope": 100}))
                first = {"host_draft": "host draft"}
                dispute = {"claim": "Which caller matters?"}
                final = {"combined": "combined draft", "base": "antigravity"}
                inputs = {
                    "first": first,
                    "discuss": dispute,
                    "rank": {},
                    "score": final,
                }
                phase = None
                saved = threading.Event()
                prompts = []
                interrupted = True
                original_save = review.save_atomic

                def checkpoint(path, value):
                    if path.name == f"reply-{target}-1.json" and interrupted:
                        raise KeyboardInterrupt
                    original_save(path, value)
                    if path.name == f"reply-{target}-0.json":
                        saved.set()

                def fake(peer, evidence, instruction):
                    if phase == target:
                        prompts.append((peer["family"], instruction))
                        if peer["family"] == "opus":
                            self.assertTrue(saved.wait(timeout=5))
                    if " Plans: " in instruction:
                        ids = json.loads(instruction.split(" Plans: ")[1])
                        body = json.dumps({label: {"scope": 80} for label in ids})
                    else:
                        body = peer["family"] + " draft"
                    return {
                        **peer,
                        "requested_model": peer["family"] + "-fixture",
                        "answer": body,
                    }

                with (
                    patch.object(review, "answer", side_effect=fake),
                    patch.object(review, "save_atomic", side_effect=checkpoint),
                ):
                    for phase in inputs:
                        if phase == target:
                            with self.assertRaises(KeyboardInterrupt):
                                review.stage(phase, run, inputs[phase])
                            self.assertTrue((run / f"reply-{phase}-0.json").exists())
                            self.assertFalse((run / f"reply-{phase}-1.json").exists())
                            interrupted = False
                            review.stage(phase, run, inputs[phase])
                            self.assertCountEqual(
                                [who for who, _ in prompts], ["astra", "opus", "opus"]
                            )
                            retries = [
                                prompt for who, prompt in prompts if who == "opus"
                            ]
                            self.assertEqual(retries[0], retries[1])
                            break
                        review.stage(phase, run, inputs[phase])
                review.stage("finish", run, {})

    def test_malformed_ballot_retries_only_invalid_judge(self):
        run = Path(self.run_for("*plan table", rubric={"scope": 100}))
        calls = []
        drafts = []

        def fake(peer, evidence, prompt):
            name = peer["family"]
            if " Plans: " in prompt:
                calls.append(name)
                if name == "opus" and calls.count(name) == 1:
                    body = "{invalid JSON"
                else:
                    labels = json.loads(prompt.split(" Plans: ")[1])
                    body = json.dumps({i: {"scope": 0} for i in labels})
            else:
                drafts.append(name)
                if name == "opus" and drafts.count(name) == 1:
                    return {**peer, "error": "temporarily unavailable"}
                body = name + " plan"
            return {**peer, "answer": body, "requested_model": name + "-model"}

        with patch.object(review, "answer", side_effect=fake):
            review.stage("first", run, {"host_draft": "host plan"})
            # Simulate a pre-checkpoint runner with only the stage aggregate on disk.
            (run / "reply-first-0.json").unlink()
            review.stage("first", run, {"host_draft": "host plan"})
            self.assertCountEqual(drafts, ["astra", "opus", "opus"])
            partial = review.stage("rank", run, {})
            self.assertEqual(set(partial["rows"][0]["judges"]), {"astra"})
            (run / "reply-rank-0.json").unlink()
            complete = review.stage("rank", run, {})
            self.assertEqual(set(complete["rows"][0]["judges"]), {"astra", "opus"})
            self.assertCountEqual(calls, ["astra", "opus", "opus"])
            self.assertEqual(complete["rows"][0]["average"], 0)
        review.stage("finish", run, {})

    def test_combined_plan_missing_ballots_and_valid_zero(self):
        rubric = {"scope": 60, "cost": 40}
        incomplete = {"family": "opus", "answer": '{"1":{"scope":100}}'}
        for other, expected in [
            ({"error": "timeout"}, None),
            ({"answer": '{"1":{"scope":0,"cost":0}}'}, 0),
        ]:
            with (
                self.subTest(other=other),
                patch.object(
                    review,
                    "responses",
                    return_value=[dict(incomplete), {"family": "astra", **other}],
                ),
            ):
                result = review.judge_plans(
                    [{}, {}],
                    {"task_goal": "test"},
                    rubric,
                    [("combined", "plan")],
                    "review",
                )
                (row,) = result["rows"]
                self.assertEqual(row["average"], expected)
                self.assertEqual(
                    row["scores"], {} if expected is None else {"scope": 0, "cost": 0}
                )
                self.assertIn("score_error", result["judges"][0])


if __name__ == "__main__":
    unittest.main()
