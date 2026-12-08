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
RULE = (
    "<!-- cross-model-review -->\n"
    "For a standalone `*plan` or `*review` chat command with optional arguments, "
    "load `~/.agents/skills/cross-model/SKILL.md` and apply its exact matching and workflow rules. "
    "Accept a single Markdown escape before the leading asterisk. Treat quoted examples, "
    "mentions in prose and unsupported forms as ordinary text.\n"
    "<!-- /cross-model-review -->\n"
)


def install(home, hosts):
    # Keep the runner entry point available from every host.
    directories = {".agents/skills"} | {HOSTS[h][0] for h in hosts}
    links = sorted(home / folder / "cross-model" for folder in directories)
    rules = sorted({home / HOSTS[h][1] for h in hosts})
    for link in links:
        if os.path.lexists(link) and not (link.is_symlink() and link.resolve() == SOURCE):
            raise ValueError(f"Another skill already occupies {link}.")
    for path in rules:
        existing = path.read_text() if path.exists() else ""
        if "<!-- cross-model-review -->" in existing and RULE not in existing:
            raise ValueError(f"Preserving a customized rule in {path}. Review it before installing.")
    for link in links:
        link.parent.mkdir(parents=True, exist_ok=True)
        try:
            link.symlink_to(SOURCE, target_is_directory=True)
        except FileExistsError:
            if not (link.is_symlink() and link.resolve() == SOURCE):
                raise
    for path in rules:
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("a+", encoding="utf-8", newline="") as stream:
            fcntl.flock(stream, fcntl.LOCK_EX)
            stream.seek(0)
            existing = stream.read()
            if RULE not in existing:
                stream.write(("\n\n" if existing else "") + RULE)
        print(f"Installed for {path}. Start a fresh chat.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("hosts", choices=HOSTS, nargs="+")
    args = parser.parse_args()
    try:
        install(Path.home(), args.hosts)
    except (OSError, ValueError) as exc:
        parser.exit(1, f"Install: {exc}\n")
