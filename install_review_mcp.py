"""Opt in to a private, versioned copy of the Parallel Pens review server."""

import hashlib
import json
import os
from pathlib import Path
import stat
import shutil
import subprocess
import sys
import tempfile
import tomllib

SOURCE = Path(__file__).resolve().parent / "skills/cross-model"
FILES = (
    "scripts/codex_review.py",
    "scripts/review.py",
    "scripts/benchmarks.py",
    "models.json",
)
SERVER = "cross_model_reviewer"
BEGIN = "# BEGIN Parallel Pens reviewer\n"
END = "# END Parallel Pens reviewer\n"


def require(ok):
    if not ok:
        raise ValueError(
            "Unexpected reviewer files or configuration. Check for conflicts or local edits."
        )


def settings(dest, executable=sys.executable):
    return (
        BEGIN
        + f"""[mcp_servers.{SERVER}]
command = {json.dumps(executable, ensure_ascii=False)}
args = ["-I", "-S", "-B", {json.dumps(str(dest/'scripts/codex_review.py'),ensure_ascii=False)}]
cwd = {json.dumps(str(dest),ensure_ascii=False)}
enabled_tools = ["review_max_discuss", "discuss", "finish"]
tool_timeout_sec = 1200
default_tools_approval_mode = "prompt"
"""
        + END
    )


def update(before, snippet, snapshots):
    original = before.decode()
    config = tomllib.loads(original)
    servers = config.setdefault("mcp_servers", {})
    target = tomllib.loads(snippet)["mcp_servers"][SERVER]
    if SERVER in servers:
        old = servers[SERVER]
        previous = Path(old["cwd"])
        require(
            previous.parent == snapshots
            and len(previous.name) == 64
            and all(c in "0123456789abcdef" for c in previous.name)
        )
        prior = settings(previous, old["command"])
        require(
            original.count(prior) == 1
            and original.count(BEGIN) == original.count(END) == 1
        )
        proposed = original.replace(prior, snippet)
    else:
        require(BEGIN not in original and END not in original)
        proposed = original + "\n" + snippet
    servers[SERVER] = target
    require(tomllib.loads(proposed) == config)
    return proposed.encode()


def check_server(dest):
    """Confirm the exact installed snapshot starts offline before registering it."""
    script = dest / "scripts/codex_review.py"
    requests = [
        (
            "initialize",
            {
                "protocolVersion": "2025-06-18",
                "capabilities": {},
                "clientInfo": {"name": "parallel-pens-installer", "version": "1"},
            },
        ),
        ("notifications/initialized", {}),
        ("tools/list", {}),
    ]
    data = ""
    for i, (method, params) in enumerate(requests):
        message = {"jsonrpc": "2.0", "method": method, "params": params}
        if i != 1:
            message["id"] = i
        data += json.dumps(message) + "\n"
    result = subprocess.run(
        [sys.executable, "-I", "-S", "-B", str(script)],
        cwd=dest,
        input=data,
        capture_output=True,
        text=True,
        timeout=15,
    )
    require(result.returncode == 0)
    hello, tools = map(json.loads, result.stdout.splitlines())
    require(hello["result"]["serverInfo"]["name"] == SERVER)
    require(
        sorted(row["name"] for row in tools["result"]["tools"])
        == ["discuss", "finish", "review_max_discuss"]
    )


def install(root):
    require(root.is_absolute() and root.is_dir() and not root.is_symlink())
    config = root / "config.toml"
    require(not config.is_symlink())
    existing = config.exists()
    if existing:
        require(config.is_file() and config.stat().st_uid == os.getuid())
    before = config.read_bytes() if existing else b""
    snapshots = root / "parallel-pens-review"
    payload = {name: (SOURCE / name).read_bytes() for name in FILES}
    digest = hashlib.sha256(
        b"".join(hashlib.sha256(data).digest() for data in payload.values())
    ).hexdigest()
    dest = snapshots / digest
    after = update(before, settings(dest), snapshots)
    for folder in (snapshots, dest, dest / "scripts"):
        folder.mkdir(mode=0o700, exist_ok=True)
        require(
            not folder.is_symlink()
            and folder.stat().st_uid == os.getuid()
            and not folder.stat().st_mode & 0o077
        )
    for name, data in payload.items():
        path = dest / name
        if not path.exists():
            with path.open("xb") as stream:
                stream.write(data)
        require(not path.is_symlink() and path.is_file() and path.read_bytes() == data)
    check_server(dest)
    if not existing:
        with config.open("xb") as stream:
            os.fchmod(stream.fileno(), 0o600)
            stream.write(after)
    elif before != after:
        mode = stat.S_IMODE(config.stat().st_mode) & 0o600
        with tempfile.NamedTemporaryFile(
            dir=root, prefix=".review-", delete=False
        ) as stream:
            os.fchmod(stream.fileno(), mode)
            stream.write(after)
            stream.flush()
            os.fsync(stream.fileno())
        require(not config.is_symlink() and config.read_bytes() == before)
        os.replace(stream.name, config)
    require(config.read_bytes() == after)
    return dest


if __name__ == "__main__":
    if sys.argv[1:] != ["--install"]:
        raise SystemExit(
            "Use --install to register the review server in your existing Codex config."
        )
    os.umask(0o077)
    try:
        root = Path(os.environ.get("CODEX_HOME") or Path.home() / ".codex").expanduser()
        require(root.is_absolute())
        root.mkdir(mode=0o700, parents=True, exist_ok=True)
        install(root)
    except (KeyError, ValueError, TypeError, OSError, subprocess.TimeoutExpired):
        raise SystemExit(
            "Cannot install safely. Check existing settings, permissions and managed block."
        ) from None
    print(
        "Review server installed. Offline handshake passed. Restart Codex and use *review max discuss."
    )
    search = f"{Path.home()}/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
    missing = [cli for cli in ("claude", "agy") if not shutil.which(cli, path=search)]
    if missing:
        print(
            "Before live use, install and sign in to these missing clients in a supported location:",
            ", ".join(missing),
        )
    print(
        "Live sign-in, network access and model responses have not been tested by setup."
    )
