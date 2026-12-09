"""Offline guardrails for the lightweight runner and independent draft barrier."""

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
