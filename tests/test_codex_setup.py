"""Check the normal installer with disposable homes, without client accounts."""

import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import install


class CodexSetup(unittest.TestCase):
    def test_interactive_explicit_choice(self):
        with patch("sys.stdin.isatty", return_value=True):
            for answer in ("", "n", "yes", "y"):
                with patch("builtins.input", return_value=answer):
                    self.assertEqual(install.wants_review(None), answer in ("yes", "y"))
        with patch("sys.stdin.isatty", return_value=False):
            self.assertFalse(install.wants_review(None))
        self.assertTrue(install.wants_review(True))
        self.assertFalse(install.wants_review(False))

    def test_python_search(self):
        with (
            patch("sys.version_info", (3, 9)),
            patch(
                "install.shutil.which",
                side_effect=lambda name: "/sample/python3.12"
                if name == "python3.12"
                else None,
            ),
        ):
            self.assertEqual(install.review_python(), "/sample/python3.12")
        with (
            patch("sys.version_info", (3, 9)),
            patch("install.shutil.which", return_value=None),
        ):
            with self.assertRaisesRegex(ValueError, "3.11"):
                install.review_python()

    def run_installer(self, home, *args):
        return subprocess.run(
            [sys.executable, "-B", str(Path(install.__file__).resolve()), *args],
            env=dict(os.environ, HOME=str(home), CODEX_HOME=str(home / ".codex")),
            stdin=subprocess.DEVNULL,
            text=True,
            capture_output=True,
            timeout=30,
        )

    def test_default_and_decline(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            for args in (["codex"], ["codex", "--no-codex-review"], ["claude"]):
                res = self.run_installer(home, *args)
                self.assertEqual(res.returncode, 0, res.stderr)
                self.assertFalse((home / ".codex/config.toml").exists())
            res = self.run_installer(home, "claude", "--codex-review")
            self.assertNotEqual(res.returncode, 0)

    def test_custom_home(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            install.install(root, ["codex"], codex_home=root / "custom")
            self.assertTrue((root / "custom/AGENTS.md").exists())
            self.assertFalse((root / ".codex/AGENTS.md").exists())

    def test_standard_install_in_empty_home(self):
        try:
            install.review_python()
        except ValueError:
            self.skipTest("Optional server requires Python 3.11+")
        with tempfile.TemporaryDirectory(prefix="Codex test ") as tmp:
            home = Path(tmp)
            config = home / ".codex/config.toml"
            for _ in range(2):
                res = self.run_installer(home, "codex", "--codex-review")
                self.assertEqual(res.returncode, 0, res.stderr)
                self.assertIn("Offline handshake passed", res.stdout)
                self.assertEqual(
                    config.read_text().count("[mcp_servers.cross_model_reviewer]"), 1
                )
                self.assertTrue(
                    (home / ".agents/skills/cross-model/scripts/review.py").is_file()
                )
