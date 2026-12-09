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
