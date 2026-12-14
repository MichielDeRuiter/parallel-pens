"""Review-only local MCP adapter for the Parallel Pens runner."""

import fcntl
import importlib
import json
import os
from pathlib import Path
import re
import secrets
import signal
import stat
import socket
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parent
# Isolated Python omits the script directory. Load the bundled runner only.
sys.path.insert(0, str(ROOT))
review = importlib.import_module("review")

SPECS = {
    "review_max_discuss": (
        "Send one frozen private code review packet to Anthropic Claude Fable and Google Antigravity Neon at xhigh. Usage may be billed. Approve only the reviewed digest and size. The host draft stays local.",
        {"run_id": 64, "packet_sha256": 64, "packet_bytes": 6, "host_draft": 16000},
    ),
    "discuss": (
        "Send the same private packet and a neutral claim on a decision-changing dispute to the responding services once. Usage may be billed.",
        {"ticket": 64, "packet_sha256": 64, "claim": 2400},
    ),
    "finish": (
        "Close the private review session without external calls.",
        {"ticket": 64},
    ),
}
TOOLS = [
    dict(
        name=name,
        description=desc,
        inputSchema=dict(
            type="object",
            additionalProperties=False,
            required=list(fields),
            properties={
                key: dict(type="string", minLength=1, maxLength=size)
                for key, size in fields.items()
            },
        ),
    )
    for name, (desc, fields) in SPECS.items()
]
SENSITIVE = re.compile(
    r"[\x00-\x09\x0b-\x1f\x7f]|@|://|\x60{3}|(?:/Users/|/home/|~/|/private/|\.env\b)|"
    r"\b(?:gh[pousr]_|github_pat_|AKIA|sk-|AIza|xox[baprs]-)[\w-]{8,}|"
    r"\b(?:password|token|secret|authorization|api[-_ ]?key)\s*[:=]|"
    r"\b[A-Za-z0-9_+/=-]{48,}\b",
    re.I,
)


class Rejected(Exception):
    pass


def validate(name, args):
    if (
        name not in SPECS
        or not isinstance(args, dict)
        or args.keys() != SPECS[name][1].keys()
    ):
        raise Rejected("Only the documented text fields are accepted.")
    for key, limit in SPECS[name][1].items():
        value = args[key]
        if not isinstance(value, str) or not value.strip() or len(value) > limit:
            raise Rejected("Check the length and type of each text field.")
        if key == "claim" and SENSITIVE.search(value):
            raise Rejected(
                "Remove potentially sensitive material, links, code or paths."
            )
    try:
        review.screen_material(args.get("claim", ""))
    except ValueError:
        raise Rejected("Remove possible credentials.")


def clean(peers):
    output = []
    for peer in peers:
        row = {
            k: peer[k]
            for k in (
                "tool",
                "family",
                "effort",
                "requested_model",
                "reported_model",
                "answer",
            )
            if k in peer
        }
        if not row.get("answer"):
            error = str(peer.get("error", "")).lower()
            row["failure"] = next(
                (
                    msg
                    for needle, msg in (
                        ("not logged", "Login unavailable"),
                        ("sign in", "Login unavailable"),
                        ("timed out", "Timeout"),
                        ("quota", "Usage limit"),
                        ("operation not permitted", "Permission denied"),
                        ("api_error", "Provider API error"),
                        ("model selection", "Model selection failed"),
                        ("network", "Network unavailable"),
                        ("nodename", "DNS unavailable"),
                    )
                    if needle in error
                ),
                "Client unavailable or no verified answer",
            )
        output.append(row)
    return output


def preflight():
    problems = []
    try:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
    except OSError:
        problems.append("Local port unavailable.")
    try:
        socket.getaddrinfo("api.anthropic.com", 443)
    except OSError:
        problems.append("Claude DNS unavailable.")
    if problems:
        raise Rejected(" ".join(problems + ["Neither reviewer was called."]))


def snapshot(args):
    # Only read a frozen state file inside the user's private runner directory.
    # Never use its stored provider selection, executable, prompt or run paths.
    rid = args["run_id"]
    if not re.fullmatch(r"chat-shortcuts-[a-z0-9_-]{8}", rid):
        raise Rejected("Expected a review run ID, without a path.")
    fd = os.open(review.BASE / rid, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        d = os.fstat(fd)
        if d.st_uid != os.getuid() or stat.S_IMODE(d.st_mode) != 0o700:
            raise Rejected("Review directory is not private.")
        if set(os.listdir(fd)) - {"state.json", "metrics.jsonl"}:
            raise Rejected(
                "Use a fresh, unsent snapshot. Check prior results before repeating a review."
            )
        file = os.open(
            "state.json", os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd
        )
        with os.fdopen(file, "rb") as f:
            fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
            st = os.fstat(f.fileno())
            if (
                st.st_mode & 0o022
                or not stat.S_ISREG(st.st_mode)
                or st.st_uid != os.getuid()
                or st.st_nlink != 1
                or st.st_size > 260000
                or st.st_mtime < time.time() - 3600
            ):
                raise Rejected("Expected a fresh private review snapshot.")
            state = json.loads(f.read(260001))
            ev = state["evidence"]
            if (
                state["mode"] != "review"
                or state["host"] != "codex"
                or set(state["flags"]) != {"max", "discuss"}
                or not (ev.get("source") or ev.get("artifact"))
                or set(ev)
                - {"source", "base_tree", "checks", "diff", "artifact", "brief"}
            ):
                raise Rejected("Expected a plain Codex max discussion review.")
            packed = review.dump(ev)
            size = len(packed.encode())
            if (
                size > review.LIMIT
                or str(size) != args["packet_bytes"]
                or review.digest(packed) != args["packet_sha256"]
            ):
                raise Rejected("Digest or size changed. Inspect the packet again.")
            review.screen_material(ev)
            if "checks" in ev:
                review.validate_checks(ev["checks"])
            preflight()
            # Prevent a second delivery of this snapshot even after a lost response.
            stamp = os.open(
                "host.json",
                os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                0o600,
                dir_fd=fd,
            )
            with os.fdopen(stamp, "w") as out:
                json.dump({"host_draft": args["host_draft"]}, out)
            return ev
    finally:
        os.close(fd)


class Session:
    def __init__(self):
        self.active = {}

    def close(self, ticket):
        _, run, _ = self.active.pop(ticket)
        review.stage("finish", run, {})

    def expire(self, now):
        for ticket, (until, _, _) in list(self.active.items()):
            if until <= now:
                self.close(ticket)

    def call(self, name, args):
        self.expire(time.monotonic())
        validate(name, args)
        if name == "review_max_discuss":
            if len(self.active) >= 3:
                raise Rejected("Finish a previous review session first.")
            ev = snapshot(args)
            digest = args["packet_sha256"]
            job = review.prepare(
                "codex",
                "*review max discuss",
                {"brief": ev["brief"], "artifact": "scoped review"},
                summary=True,
            )
            run = job["run"]
            keep = False
            try:
                expected = [
                    ("claude", "fable", "xhigh"),
                    ("antigravity", "neon", "xhigh"),
                ]
                if [
                    (p["tool"], p["family"], p["effort"]) for p in job["peers"]
                ] != expected:
                    raise Rejected("Unexpected model selection.")
                # Copy only the checked evidence into trusted, pinned runner state.
                path = Path(run) / "state.json"
                state = review.load(path)
                state["evidence"] = ev
                # Only the server can opt into the longer per-client deadline.
                for peer in state["peers"]:
                    peer["codex_review"] = True
                review.save_atomic(path, state)
                first = review.stage("first", run, {"host_draft": args["host_draft"]})
                if first["packet_sha256"] != digest:
                    raise Rejected(
                        "Unexpected packet digest. Do not repeat the request."
                    )
                first["peers"] = clean(first["peers"])
                first["client_timeout_seconds"] = review.CODEX_REVIEW_TIMEOUT
                if any(p.get("answer") for p in first["peers"]):
                    ticket = secrets.token_hex(16)
                    self.active[ticket] = (time.monotonic() + 1800, run, digest)
                    first["ticket"] = ticket
                    keep = True
                return first
            finally:
                if not keep:
                    review.stage("finish", run, {})
        ticket = args["ticket"]
        if ticket not in self.active:
            raise Rejected(
                "Missing or expired review. Do not repeat a paid request automatically."
            )
        if name == "finish":
            self.close(ticket)
            return {"closed": True}
        _, run, digest = self.active[ticket]
        if args["packet_sha256"] != digest:
            raise Rejected("Discussion requires the identical packet digest.")
        try:
            return {
                "peers": clean(review.stage("discuss", run, {"claim": args["claim"]}))
            }
        finally:
            self.close(ticket)


def dispatch(session, method, params):
    if method == "initialize":
        version = params.get("protocolVersion")
        if version not in ("2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"):
            version = "2025-11-25"
        return dict(
            protocolVersion=version,
            capabilities={"tools": {}},
            serverInfo={"name": "cross_model_reviewer", "version": "1.1.0"},
        )
    if method == "ping":
        return {}
    if method == "tools/list":
        return {"tools": TOOLS}
    if method != "tools/call":
        raise KeyError
    try:
        result = session.call(params.get("name"), params.get("arguments"))
        return {
            "content": [
                {"type": "text", "text": json.dumps(result, ensure_ascii=False)}
            ]
        }
    except Exception as exc:
        message = (
            str(exc)
            if isinstance(exc, Rejected)
            else "Review failed. Raw client details withheld."
        )
        return {"isError": True, "content": [{"type": "text", "text": message}]}


def serve():
    session = Session()
    try:
        for line in sys.stdin:
            rid = None
            try:
                msg = json.loads(line)
                if "id" not in msg:
                    continue
                rid = msg["id"]
                response = {
                    "result": dispatch(session, msg["method"], msg.get("params", {}))
                }
            except Exception:
                response = {
                    "error": {
                        "code": -32600,
                        "message": "Invalid or unsupported request",
                    }
                }
            print(json.dumps({"jsonrpc": "2.0", "id": rid, **response}), flush=True)
    finally:
        session.expire(float("inf"))


if __name__ == "__main__":
    os.umask(0o077)
    home = Path.home()
    env = {
        k: os.environ[k]
        for k in (
            "TMPDIR",
            "USER",
            "LOGNAME",
            "LANG",
            "LC_ALL",
            "__CF_USER_TEXT_ENCODING",
        )
        if k in os.environ
    }
    os.environ.clear()
    os.environ.update(
        env,
        HOME=str(home),
        PATH=f"{home}/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
    )
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    with tempfile.TemporaryDirectory(prefix="reviewer-stdio-") as tmp:
        os.chdir(tmp)
        serve()
