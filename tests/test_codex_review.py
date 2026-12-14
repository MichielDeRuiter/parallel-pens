import json
from pathlib import Path
import subprocess
import sys
import time
import unittest
from unittest.mock import patch

sys.path.insert(
    0, str(Path(__file__).resolve().parents[1] / "skills/cross-model/scripts")
)
import codex_review as p


class StartupTests(unittest.TestCase):
    def test_both_failures_are_reported_without_raw_diagnostics(self):
        with (
            patch.object(p.socket, "socket", side_effect=PermissionError("hidden")),
            patch.object(p.socket, "getaddrinfo", side_effect=OSError("hidden")),
        ):
            with self.assertRaisesRegex(
                p.Rejected,
                r"^Local port unavailable. Claude DNS unavailable. Neither reviewer was called.$",
            ):
                p.preflight()
        rows = p.clean(
            [
                {
                    "tool": "claude",
                    "error": '{"modelUsage":{},"terminal_reason":"api_error"}',
                }
            ]
        )
        self.assertEqual(rows, [{"tool": "claude", "failure": "Provider API error"}])


class Tests(unittest.TestCase):
    def start_patch(self, patcher):
        patcher.start()
        self.addCleanup(patcher.stop)

    def setUp(self):
        self.session = p.Session()
        self.addCleanup(self.session.expire, float("inf"))
        self.calls = []
        self.expected = {
            "brief": "Review this change.",
            "artifact": "synthetic example",
        }
        self.job = p.review.prepare(
            "codex",
            "*review max discuss",
            self.expected,
            summary=True,
        )
        self.addCleanup(p.review.stage, "finish", self.job["run"], {})
        self.first = {
            "run_id": Path(self.job["run"]).name,
            "packet_sha256": self.job["packet_sha256"],
            "packet_bytes": str(self.job["scope"]["packet_bytes"]),
            "host_draft": "Local only draft.",
        }
        self.follow = dict(
            packet_sha256=self.first["packet_sha256"],
            claim="Is the result reproducible?",
        )
        self.start_patch(patch.object(p, "preflight", return_value=None))
        self.fail = set()
        ids = {"claude": "claude-fable-5-2", "antigravity": "gemini-4-neon-xhigh"}
        self.start_patch(
            patch.object(p.review, "catalog", side_effect=lambda tool, *a: [ids[tool]])
        )
        self.start_patch(patch.object(p.review, "captured", side_effect=self.fake))
        self.start_patch(
            patch.object(
                p.review.subprocess,
                "run",
                side_effect=AssertionError("unexpected subprocess"),
            )
        )
        self.start_patch(
            patch.object(p.review, "fetch", side_effect=AssertionError("network"))
        )

    def fake(self, args, cwd, data=None, **kw):
        self.assertEqual(kw["timeout"], 900)
        self.assertFalse(list(cwd.iterdir()))
        client = Path(args[0]).name
        model = args[args.index("--model") + 1]
        if client == "agy":
            self.assertIn("--sandbox", args)
            self.assertIn("--disable-slash-commands", args)
            self.assertEqual(
                set(
                    json.loads(args[args.index("--settings") + 1])["permissions"][
                        "deny"
                    ]
                ),
                {
                    x + "(*)"
                    for x in (
                        "read_file",
                        "write_file",
                        "command",
                        "mcp",
                        "read_url",
                        "execute_url",
                    )
                },
            )
            data = json.loads(data)["message"]["content"]
        else:
            self.assertEqual(client, "claude")
            self.assertTrue(
                {
                    "--safe-mode",
                    "--no-session-persistence",
                    "--strict-mcp-config",
                    "--no-chrome",
                }
                <= set(args)
            )
            self.assertEqual(args[args.index("--tools") + 1], "")
        self.assertNotIn(self.first["host_draft"], data)
        self.assertEqual(
            data.split("FROZEN MATERIAL\n")[-1], p.review.render_material(self.expected)
        )
        self.calls.append((client, data, cwd))
        if client in self.fail:
            raise ValueError("Login failed. SENSITIVE diagnostics.")
        if client == "agy":
            return json.dumps(
                {
                    "event": "result",
                    "result": {
                        "status": "SUCCESS",
                        "response": "Synthetic peer",
                        "model": model,
                    },
                }
            )
        return json.dumps({"model": model, "result": "Synthetic peer"})

    def run_first(self):
        return self.session.call("review_max_discuss", self.first)

    def test_large_code_packet(self):
        path = Path(self.job["run"]) / "state.json"
        state = json.loads(path.read_text())
        ev = state["evidence"]
        ev.update(
            source={"fixture.py": "print('sample')\n" * 12000},
            checks=[
                {
                    "name": "TestFixture",
                    "result": "pass",
                    "covers": "Synthetic example.",
                }
            ],
        )
        ev["artifact"] += "." * (239768 - len(p.review.dump(ev).encode()))
        packet = p.review.dump(ev)
        self.assertEqual(len(packet.encode()), 239768)
        self.expected = ev
        self.first.update(packet_bytes="239768", packet_sha256=p.review.digest(packet))
        state["first_prompt"] = "DO NOT FORWARD THIS UNTRUSTED PROMPT"
        state["peers"] = []
        path.write_text(p.review.dump(state))
        result = self.run_first()
        self.assertEqual(len(self.calls), 2)
        self.assertTrue(
            all("DO NOT FORWARD" not in prompt for _, prompt, _ in self.calls)
        )
        self.assertEqual(result["packet_sha256"], self.first["packet_sha256"])
        self.session.call("finish", {"ticket": result["ticket"]})

    def test_timeout_is_bounded_and_does_not_resend(self):
        def timeout(args, cwd, data, **kwargs):
            self.assertEqual(kwargs["timeout"], 900)
            raise subprocess.TimeoutExpired(["hidden" * 200], kwargs["timeout"])

        with patch.object(p.review, "captured", side_effect=timeout) as client:
            result = self.run_first()
        self.assertEqual(client.call_count, 2)
        self.assertEqual([row["failure"] for row in result["peers"]], ["Timeout"] * 2)
        self.assertNotIn("hidden", str(result))
        self.assertNotIn("ticket", result)
        with self.assertRaises(p.Rejected):
            self.run_first()

    def test_normal_clients_retain_original_timeout(self):
        for peer in self.job["peers"]:
            with patch.object(p.review, "captured", side_effect=OSError) as client:
                with self.assertRaises(OSError):
                    p.review.invoke(peer, Path.cwd(), "fixture", "fixture")
                self.assertEqual(client.call_args.kwargs["timeout"], 480)

    def test_discussion(self):
        result = self.run_first()
        self.assertEqual(result["client_timeout_seconds"], 900)
        self.assertEqual(
            [x["reported_model"] for x in result["peers"]],
            ["claude-fable-5-2", "gemini-4-neon-xhigh"],
        )
        self.assertEqual(
            result["host_sha256"], p.review.digest(self.first["host_draft"])
        )
        self.assertEqual(len(self.calls), 2)
        ticket = result["ticket"]
        run = Path(self.session.active[ticket][1])
        args = dict(self.follow, ticket=ticket)
        with self.assertRaises(p.Rejected):
            self.session.call("discuss", dict(args, packet_sha256="changed"))
        self.session.call("discuss", args)
        self.assertEqual(len(self.calls), 4)
        self.assertEqual(len(set(c[2] for c in self.calls)), 4)
        for _, prompt, _ in self.calls[2:]:
            self.assertIn(args["claim"], prompt)
            self.assertNotIn("Synthetic peer", prompt)
        self.assertFalse(run.exists())
        with self.assertRaises(p.Rejected):
            self.session.call("discuss", args)

    def test_partial_and_cleanup(self):
        self.fail = {"agy"}
        result = self.run_first()
        self.assertNotIn("SENSITIVE", str(result))
        self.assertIn("failure", result["peers"][1])
        self.session.call("discuss", dict(self.follow, ticket=result["ticket"]))
        self.assertEqual(len(self.calls), 3)
        self.assertEqual(self.calls[-1][0], "claude")

    def test_both_failed(self):
        self.fail = {"agy", "claude"}
        result = self.run_first()
        self.assertNotIn("ticket", result)
        self.assertFalse(self.session.active)
        self.assertNotIn("SENSITIVE", str(result))

    def test_abort(self):
        for field in [
            "files",
            "cwd",
            "command",
            "env",
            "run",
            "model",
            "shortcut",
            "source",
            "checks",
        ]:
            with self.assertRaises(p.Rejected):
                self.session.call(
                    "review_max_discuss", dict(self.first, **{field: "x"})
                )
        for changes in [
            dict(packet_sha256="0" * 64),
            dict(packet_bytes="1"),
            dict(run_id="../badpath"),
            dict(host_draft="x" * 16001),
        ]:
            with self.assertRaises(p.Rejected):
                self.session.call("review_max_discuss", dict(self.first, **changes))
        self.assertFalse(self.calls)

    def test_close(self):
        result = self.run_first()
        self.session.call("finish", {"ticket": result["ticket"]})
        self.assertFalse(self.session.active)
        with self.assertRaises(p.Rejected):
            self.run_first()
        self.session.expire(time.monotonic() + 1801)
        self.assertFalse(self.session.active)

    def test_connectivity_failure(self):
        with patch.object(p, "preflight", side_effect=p.Rejected("offline")):
            with self.assertRaises(p.Rejected):
                self.run_first()
        self.assertFalse(self.calls)
        self.assertFalse((Path(self.job["run"]) / "host.json").exists())
        self.run_first()

    def test_changed_packet(self):
        path = Path(self.job["run"]) / "state.json"
        old = json.loads(path.read_text())
        old["evidence"]["artifact"] = "unapproved"
        path.write_text(json.dumps(old))
        with self.assertRaises(p.Rejected):
            self.run_first()
        self.assertFalse(self.calls)

    def test_stdio(self):
        requests = [
            ("initialize", {"protocolVersion": "2025-06-18"}),
            ("tools/list", {}),
            (
                "tools/call",
                {"name": "review_max_discuss", "arguments": {"files": ["x"]}},
            ),
        ]
        data = "".join(
            json.dumps(dict(jsonrpc="2.0", id=i, method=m, params=params)) + "\n"
            for i, (m, params) in enumerate(requests)
        )
        with subprocess.Popen(
            [sys.executable, "-I", "-B", "-S", str(p.ROOT / "codex_review.py")],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            text=True,
        ) as proc:
            answers = [
                json.loads(x)["result"]
                for x in proc.communicate(data, timeout=10)[0].splitlines()
            ]
        self.assertEqual(answers[0]["protocolVersion"], "2025-06-18")
        self.assertEqual({x["name"] for x in answers[1]["tools"]}, set(p.SPECS))
        self.assertTrue(answers[2]["isError"])


if __name__ == "__main__":
    unittest.main()
