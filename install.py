"""Install the shared skill and its two chat triggers for selected hosts."""
import argparse
import fcntl
import os
from pathlib import Path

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


def install(home, hosts):
    # Keep the runner entry point available from every host.
    directories = {".agents/skills"} | {HOSTS[h][0] for h in hosts}
    links = sorted(home / folder / "cross-model" for folder in directories)
    rules = sorted({home / HOSTS[h][1] for h in hosts})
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


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("hosts", choices=HOSTS, nargs="+")
    args = parser.parse_args()
    try:
        install(Path.home(), args.hosts)
    except (OSError, ValueError) as exc:
        parser.exit(1, f"Install: {exc}\n")
