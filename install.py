"""Install the shared skill and its two chat triggers for selected hosts."""
import argparse
import fcntl
import os
from pathlib import Path
import shutil
import subprocess
import sys

SOURCE = Path(__file__).resolve().parent / "skills/cross-model"
HOSTS = {
    "codex": (".agents/skills", ".codex/AGENTS.md"),
    "claude": (".claude/skills", ".claude/CLAUDE.md"),
    "antigravity": (".gemini/config/skills", ".gemini/config/AGENTS.md"),
}
ORIGINAL_RULE = (
    "<!-- cross-model-review -->\n"
    "For a standalone `*plan` or `*review` chat command with optional arguments, "
    "load `~/.agents/skills/cross-model/SKILL.md` and apply its exact matching and workflow rules. "
    "Accept a single Markdown escape before the leading asterisk. Treat quoted examples, "
    "mentions in prose and unsupported forms as ordinary text.\n"
    "<!-- /cross-model-review -->\n"
)


RULE = (
    "<!-- cross-model-review -->\n"
    "Load `~/.agents/skills/cross-model/SKILL.md` for standalone `*plan` and `*review` "
    "shortcuts with optional arguments. Also recognize explicit requests such as "
    "“Run it with *plan max discuss” or “Now actually *plan max discuss it” and a "
    "standalone triple-backtick block containing only `*plan max discuss` "
    "(no label, text or plaintext). Apply the skill's whole-message matching before "
    "calling any provider. Allow one Markdown escape before the asterisk. Ignore "
    "quoted examples, negations, incidental mentions and extra instructions.\n"
    "<!-- /cross-model-review -->\n"
)


def update_rule(existing, path):
    if "<!-- cross-model-review -->" not in existing:
        return existing + ("\n\n" if existing else "") + RULE
    if existing.count("<!-- cross-model-review -->") == 1:
        for known in (RULE, ORIGINAL_RULE):
            for newline in ("\n", "\r\n"):
                old = known.replace("\n", newline)
                if old in existing:
                    return existing.replace(old, RULE.replace("\n", newline), 1)
    raise ValueError(f"Preserving a customized rule in {path}. Review it before installing.")


def install(home, hosts, *, codex_home=None):
    # Keep the runner entry point available from every host.
    directories = {".agents/skills"} | {HOSTS[h][0] for h in hosts}
    links = sorted(home / folder / "cross-model" for folder in directories)
    rules = sorted({
        codex_home / "AGENTS.md" if h == "codex" and codex_home else home / HOSTS[h][1]
        for h in hosts
    })
    for link in links:
        if os.path.lexists(link) and not (link.is_symlink() and link.resolve() == SOURCE):
            raise ValueError(f"Another skill already occupies {link}.")
    for path in rules:
        if path.exists():
            update_rule(path.read_bytes().decode("utf-8"), path)
    for link in links:
        link.parent.mkdir(parents=True, exist_ok=True)
        try:
            link.symlink_to(SOURCE, target_is_directory=True)
        except FileExistsError:
            if not (link.is_symlink() and link.resolve() == SOURCE):
                raise
    for path in rules:
        path.parent.mkdir(parents=True, exist_ok=True)
        if not path.exists():
            path.touch(exist_ok=True)
        with path.open("r+", encoding="utf-8", newline="") as stream:
            fcntl.flock(stream, fcntl.LOCK_EX)
            stream.seek(0)
            existing = stream.read()
            updated = update_rule(existing, path)
            if updated != existing:
                stream.seek(0)
                stream.write(updated)
                stream.truncate()
        print(f"Installed for {path}. Start a fresh chat.")


def wants_review(choice):
    if choice is not None:
        return choice
    if not sys.stdin.isatty():
        return False
    print(
        "Optional Codex integration for *review max discuss.\n"
        "This registers a local server in Codex config.toml. It runs as you, outside "
        "the project shell. With your approval, Claude and Antigravity receive "
        "a selected review packet using your accounts. Usage may be billed.\n"
        "Setup sends no review material. Other shortcuts stay unchanged."
    )
    try:
        return input("Enable or update the review server? [y/N] ").strip().lower() in ("y", "yes")
    except EOFError:
        return False


def review_python():
    if sys.version_info >= (3, 11):
        return sys.executable
    for minor in range(14, 10, -1):
        candidate = shutil.which(f"python3.{minor}")
        if candidate:
            return candidate
    raise ValueError("The optional review server needs Python 3.11+. Run this installer with that interpreter.")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("hosts", choices=HOSTS, nargs="+")
    parser.add_argument(
        "--codex-review", action=argparse.BooleanOptionalAction, default=None,
        help="Register the local Claude and Antigravity review server in Codex config.toml. "
        "Prompts in a terminal and defaults to no change otherwise.",
    )
    args = parser.parse_args(argv)
    if args.codex_review and "codex" not in args.hosts:
        parser.error("--codex-review requires the codex host")
    try:
        enable = "codex" in args.hosts and wants_review(args.codex_review)
        if enable:
            python = review_python()
        codex_home = None
        if "codex" in args.hosts and os.environ.get("CODEX_HOME"):
            codex_home = Path(os.environ["CODEX_HOME"]).expanduser()
            if not codex_home.is_absolute():
                raise ValueError("Use an absolute path for CODEX_HOME.")
        install(Path.home(), args.hosts, codex_home=codex_home)
        sys.stdout.flush()
        if enable:
            script = Path(__file__).resolve().with_name("install_review_mcp.py")
            result = subprocess.run([python, "-I", "-S", "-B", str(script), "--install"])
            if result.returncode:
                parser.exit(1, "Skill installed. Review server setup failed. Check the message above.\n")
        elif "codex" in args.hosts:
            print("Review server settings unchanged. To opt in, run python3 install.py codex --codex-review")
    except (OSError, ValueError) as exc:
        parser.exit(1, f"Install: {exc}\n")


if __name__ == "__main__":
    main()
