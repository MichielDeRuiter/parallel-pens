"""Offline guardrails for the lightweight runner and independent draft barrier."""

import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(
    0, str(Path(__file__).resolve().parents[1] / "skills/cross-model/scripts")
)
import review


class PerformanceTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        base = patch.object(review, "BASE", self.root)
        base.start()
        self.addCleanup(base.stop)

    def test_summary_retains_the_exact_frozen_packet_and_cleans_up(self):
        data = {"brief": "review this", "artifact": "sensitive work product " * 400}
        p = review.prepare("codex", "*review", data, summary=True)
        run = Path(p["run"])
        self.assertNotIn("work product", review.dump(p))
        self.assertEqual(p["scope"]["packet_bytes"], len(review.dump(data).encode()))
        self.assertEqual(review.stage("material", run, {}), data)
        self.assertEqual(p["packet_sha256"], review.digest(review.dump(data)))
        review.stage("finish", run, {})
        self.assertFalse(run.exists())

    def test_prefetch_is_blind_and_partial_failures_do_not_trigger_extra_calls(self):
        data = {"brief": "assess", "artifact": "draft", "rubric": {"fit": 100}}
        p = review.prepare("codex", "*review claude table", data)
        run = Path(p["run"])
        host = {
            "host_draft": "host view",
            "host_plan": "host remedy",
            "scores": {"fit": 70},
        }

        def fake(peer, cwd, prompt, model):
            self.assertNotIn("host view", prompt)
            self.assertIn('"fit": 100', prompt)
            return (
                review.dump({"findings": "private peer result", "plan": "peer remedy"}),
                model,
                {"input_tokens": 18},
            )

        with (
            patch.object(review, "resolve", return_value="opus"),
            patch.object(review, "invoke", side_effect=fake) as call,
        ):
            for _ in range(2):
                self.assertEqual(review.stage("prefetch", run, {}), {"ready": True})
            self.assertFalse((run / "first.json").exists())
            with self.assertRaisesRegex(ValueError, "Freeze the host"):
                review.stage("metrics", run, {})
            self.assertFalse((run / "host.json").exists())
            with self.assertRaises(ValueError):
                review.stage("first", run, dict(host, host_draft=""))
            with self.assertRaises(ValueError):
                review.stage("first", run, dict(host, rubric={"speed": 100}))
            with self.assertRaises(FileNotFoundError):
                review.stage("rank", run, {})
            result = review.stage("first", run, host)
            self.assertEqual(review.load(run / "host.json"), host)
            self.assertEqual(result["peers"][0]["findings"], "private peer result")
            call.assert_called_once()
            with self.assertRaises(ValueError):
                review.stage("first", run, dict(host, host_draft="changed"))
            call.side_effect = ValueError("offline")
            retry = review.stage("first", run, host)
            self.assertEqual(retry["peers"][0]["findings"], "private peer result")
            self.assertEqual(call.call_count, 2)
        records = review.stage("metrics", run, {})
        attempts = [x for x in records if "tool" in x]
        self.assertEqual(len(attempts), 2)
        self.assertEqual(attempts[0]["input_tokens"], 18)
        self.assertEqual(attempts[0]["requested_model"], "opus")
        self.assertEqual(attempts[0]["effort"], "high")
        self.assertNotIn("input_tokens", attempts[1])
        self.assertNotIn("private peer result", review.dump(records))
        self.assertNotIn("host view", review.dump(records))
        self.assertNotIn("offline", review.dump(records))
        review.stage("finish", run, {})

    def test_prefetch_for_each_host_and_mode_shares_no_answers(self):
        for host in review.TOOLS:
            for shortcut in ("*plan", "*review"):
                with self.subTest(host=host, shortcut=shortcut):
                    p = review.prepare(
                        host, shortcut, {"brief": "goal", "artifact": "work"}
                    )
                    run = Path(p["run"])

                    def fake(peer, cwd, prompt, model):
                        self.assertNotIn("hidden", prompt)
                        return ("hidden " + peer["tool"], model, {"output_tokens": 8})

                    with (
                        patch.object(review, "resolve", return_value="requested"),
                        patch.object(review, "invoke", side_effect=fake) as call,
                    ):
                        self.assertEqual(
                            review.stage("prefetch", run, {}), {"ready": True}
                        )
                        self.assertNotIn(
                            "hidden", review.dump(review.stage("material", run, {}))
                        )
                        host_data = {"host_draft": "hidden host"}
                        first = review.stage("first", run, host_data)
                        self.assertEqual(
                            {p["tool"] for p in first["peers"]},
                            set(review.TOOLS) - {host},
                        )
                        self.assertEqual(review.stage("first", run, host_data), first)
                        self.assertEqual(call.call_count, 2)
                        self.assertEqual(
                            sum(
                                1
                                for r in review.stage("metrics", run, {})
                                if "tool" in r
                            ),
                            2,
                        )
                    review.stage("finish", run, {})

    def test_usage_is_allowlisted_and_cache_and_reasoning_count_once(self):
        cases = [
            (
                "claude",
                {
                    "input_tokens": 2,
                    "cache_creation_input_tokens": 11,
                    "cache_read_input_tokens": 3,
                },
                16,
            ),
            (
                "antigravity",
                {"input_tokens": 16, "cache_read_tokens": 3, "thinking_tokens": 4},
                16,
            ),
            (
                "codex",
                {
                    "input_tokens": 16,
                    "cached_input_tokens": 3,
                    "reasoning_output_tokens": 4,
                },
                16,
            ),
        ]
        for tool, usage, total in cases:
            metrics = review.usage_metrics(
                tool,
                {
                    "usage": dict(usage, output_tokens=9, secret_detail="omit me"),
                    "total_cost_usd": 0.012,
                },
            )
            self.assertEqual(metrics["input_tokens"], total)
            self.assertEqual(metrics["cache_read_tokens"], 3)
            self.assertEqual(metrics["output_tokens"], 9)
            self.assertEqual(metrics["cost_usd"], 0.012)
            self.assertNotIn("secret_detail", metrics)
        self.assertEqual(
            review.usage_metrics(
                "codex",
                {
                    "usage": {"input_tokens": -1, "output_tokens": False},
                    "total_cost_usd": float("nan"),
                },
            ),
            {},
        )
        self.assertEqual(review.usage_metrics("claude", {"usage": None}), {})

    def test_git_reads_are_batched_in_scope_and_fail_closed(self):
        def git(*args):
            return review.git(self.root, *args).decode().strip()

        git("init", "-q")
        files = [
            "dir/a [x].py",
            "dir/name with space.py",
            "dir/删除.py",
            "dir/empty.py",
        ] + [f"dir/f{i}.py" for i in range(65)]
        (self.root / "dir").mkdir()
        for name in files:
            (self.root / name).write_text("" if "empty" in name else name + "\n")
        git("add", "dir")
        tree = git("write-tree")
        (self.root / files[2]).unlink()
        (self.root / files[0]).write_text("changed\n")
        with patch.object(subprocess, "run", wraps=subprocess.run) as cmd:
            packet = review.source_packet(self.root, files[::-1], tree)
            self.assertLessEqual(cmd.call_count, 8)
        self.assertEqual(
            list(packet["source"]), [f for f in reversed(files) if f != files[2]]
        )
        self.assertIn("-dir/删除.py", packet["diff"])
        self.assertIn("-dir/a [x].py", packet["diff"])
        self.assertEqual(packet["source"][files[3]], "")
        (self.root / ".gitignore").write_text("dir/f8.py\n")
        with self.assertRaisesRegex(ValueError, "Ignored"):
            review.source_packet(self.root, files, tree)
        with patch.object(
            review,
            "git",
            side_effect=[b"100644 blob abc 2\ta.py\0", b"abc blob 2\nx\n"],
        ):
            with self.assertRaisesRegex(ValueError, "Truncated"):
                list(review.baseline_files(self.root, tree, ["a.py"]))

    def test_compact_packet_round_trips_all_source_and_unified_hunks(self):
        name = "a file.py"
        path = self.root / name
        review.git(self.root, "init", "-q")
        original = "".join(f'row {i} = "quoted" ✎\r\n' for i in range(150))
        path.write_bytes(original.encode())
        review.git(self.root, "add", name)
        base = review.git(self.root, "write-tree").decode().strip()
        text = (
            original.replace("row 9 =", "++ b/fake\nrow 9 =")
            .replace("row 80 =", "changed =")
            .rstrip()
        )
        path.write_bytes(text.encode())
        packet = review.source_packet(self.root, [name], base)
        packet.update(brief="test", artifact="quoted\nsource\n")
        compact = review.render_material(packet)
        self.assertLess(len(compact.encode()), len(review.dump(packet).encode()))
        meta, _, raw = compact.split("\n", 2)
        self.assertEqual(json.loads(meta)["brief"], "test")
        current, restored = [], []
        while raw:
            header, raw = raw.split("\n", 1)
            kind, label, size = json.loads(header)
            part, raw = raw[:size], raw[size + 1 :]
            if kind == "artifact":
                self.assertEqual(part, packet["artifact"])
                continue
            self.assertEqual(label, name)
            if kind == "unchanged":
                current.append(part)
                continue
            self.assertEqual(kind, "diff")
            restored.append(part)
            if part.startswith("@@ "):
                previous = None
                for line in part.split("\n")[1:]:
                    if line.startswith((" ", "+")):
                        current.append(line[1:] + "\n")
                    if line.startswith("\\ No newline") and previous in (" ", "+"):
                        current[-1] = current[-1].removesuffix("\n")
                    previous = line[0]
        self.assertEqual("".join(current), text)
        self.assertEqual("\n".join(restored), packet["diff"])
        inconsistent = dict(packet, source={name: "inconsistent"})
        self.assertEqual(
            review.render_material(inconsistent), review.dump(inconsistent)
        )
        small = {"source": {"a.py": "a"}, "diff": ""}
        self.assertEqual(review.render_material(small), review.dump(small))
