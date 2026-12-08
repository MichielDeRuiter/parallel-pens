import tempfile
import unittest
from pathlib import Path
from install import HOSTS, RULE, SOURCE, install


class InstallationTests(unittest.TestCase):
    def test_all_hosts_share_one_copy_and_preserve_other_rules_on_reinstall(self):
        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            for _, rule in HOSTS.values():
                path = home / rule
                path.parent.mkdir(parents=True)
                path.write_bytes(b"Existing rules\r\n")
            install(home, HOSTS)
            install(home, HOSTS)
            for folder, rule in HOSTS.values():
                self.assertEqual((home / folder / "cross-model").resolve(), SOURCE)
                content = (home / rule).read_bytes()
                self.assertTrue(content.startswith(b"Existing rules\r\n"))
                self.assertEqual(content.count(RULE.encode()), 1)

    def test_conflicting_skill_stops_before_modifying_host_rules(self):
        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            conflict = home / ".claude/skills/cross-model"
            conflict.mkdir(parents=True)
            with self.assertRaises(ValueError):
                install(home, ["claude"])
            self.assertFalse((home / ".claude/CLAUDE.md").exists())
            self.assertFalse((home / ".agents/skills/cross-model").exists())
