from pathlib import Path
import sys
import tempfile
import unittest

if sys.version_info >= (3, 11):
    import install_review_mcp as installer


@unittest.skipUnless(sys.version_info >= (3, 11), "Optional installer uses tomllib")
class ReviewInstall(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.cfg = self.root / "config.toml"
        self.original = b'[mcp_servers.existing]\ncommand = "keep"\n'
        self.cfg.write_bytes(self.original)

    def test_repeat(self):
        dest = installer.install(self.root)
        first = self.cfg.read_bytes()
        self.assertTrue(first.startswith(self.original))
        self.assertTrue((dest / "scripts/codex_review.py").is_file())
        self.assertIn(b'default_tools_approval_mode = "prompt"', first)
        installer.install(self.root)
        self.assertEqual(first, self.cfg.read_bytes())
        (dest / "scripts/codex_review.py").write_text("changed")
        with self.assertRaises(ValueError):
            installer.install(self.root)

    def test_preserve_changes(self):
        installer.install(self.root)
        changed = self.cfg.read_bytes().replace(b"1200", b"1300")
        self.cfg.write_bytes(changed)
        with self.assertRaises(ValueError):
            installer.install(self.root)
        self.assertEqual(changed, self.cfg.read_bytes())

    def test_symlink(self):
        (self.root / "parallel-pens-review").symlink_to(self.root)
        with self.assertRaises(ValueError):
            installer.install(self.root)
        self.assertEqual(self.original, self.cfg.read_bytes())

    def test_first_launch_without_config(self):
        root = self.root / "fresh"
        root.mkdir()
        installer.install(root)
        config = root / "config.toml"
        self.assertEqual(config.stat().st_mode & 0o777, 0o600)
        self.assertEqual(
            list(installer.tomllib.loads(config.read_text())["mcp_servers"]),
            [installer.SERVER],
        )

    def test_failed_handshake_leaves_config_alone(self):
        from unittest.mock import patch

        with patch.object(installer, "check_server", side_effect=ValueError):
            with self.assertRaises(ValueError):
                installer.install(self.root)
        self.assertEqual(self.original, self.cfg.read_bytes())

    def test_update_preserves_planner_and_other_servers(self):
        previous = (
            self.original + b'[mcp_servers.cross_model_planner]\ncommand = "keep-me"\n'
        )
        self.cfg.write_bytes(previous)
        installer.install(self.root)
        text = self.cfg.read_text()
        self.cfg.write_text(text.replace(installer.sys.executable, "/old/python3"))
        installer.install(self.root)
        self.assertEqual(text, self.cfg.read_text())
        self.assertTrue(self.cfg.read_bytes().startswith(previous))
