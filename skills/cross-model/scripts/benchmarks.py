"""Read public model comparisons on demand. Source requests contain no project data."""

import argparse
import concurrent.futures
import csv
import datetime as dt
import io
import json
import os
import re
import tempfile
import time
import urllib.parse
import urllib.request
from pathlib import Path

CACHE = Path.home() / ".cache/chat-shortcuts/benchmarks"
INTERVAL = 86400
ARENA = "https://datasets-server.huggingface.co/rows?"
LIVEBENCH = "https://livebench.ai"
REVIEWBENCH = "https://review-bench.ai/api/leaderboard/metrics?severities=High&preference=balanced"


def fetch(url):
    request = urllib.request.Request(
        url, headers={"User-Agent": "chat-shortcuts-public-benchmarks/1"}
    )
    with urllib.request.urlopen(request, timeout=30) as response:
        data = response.read(6_000_001)
    if len(data) > 6_000_000:
        raise ValueError("Publisher response exceeds size limit")
    return data.decode("utf-8-sig")


def arena(category="overall"):
    params = dict(
        dataset="lmarena-ai/leaderboard-dataset",
        config="text",
        split="latest",
        offset=0,
        length=100,
    )
    endpoint = ARENA
    if category == "coding":
        params["length"] = 30
        endpoint = ARENA.replace("/rows?", "/filter?")
        params["where"] = """\"category\" = 'coding'"""
    url = endpoint + urllib.parse.urlencode(params)
    rows = [entry["row"] for entry in json.loads(fetch(url))["rows"]]
    return {
        "url": "https://huggingface.co/datasets/lmarena-ai/leaderboard-dataset",
        "metric": f"Arena text preference rating, {category}, first {params['length']} published rows",
        "rows": [
            {
                "model": r["model_name"],
                "value": r["rating"],
                "low": r["rating_lower"],
                "high": r["rating_upper"],
                "release": r["leaderboard_publish_date"],
            }
            for r in rows
            if r["category"] == category
        ],
    }


def livebench():
    index = fetch(LIVEBENCH)
    script = re.search(r'src="(\./static/js/main\.[a-zA-Z0-9]+\.js)"', index)
    if not script:
        raise ValueError("Publisher changed its release listing")
    page = fetch(LIVEBENCH + "/" + script.group(1)[2:])
    releases = sorted(set(re.findall(r'"(20\d{6})"', page)), reverse=True)
    for release in releases[:4]:
        url = f"{LIVEBENCH}/data/{release}/table.csv"
        rows = list(csv.DictReader(io.StringIO(fetch(url))))
        if not rows or "reasoning" not in rows[0] or "coding" not in rows[0]:
            continue
        result = []
        for r in rows:
            # A missing effort designation is unknown until confirmed by the publisher.
            record = {
                "model": r["model"],
                "release": release,
                "reasoning": r["reasoning"],
                "coding": r["coding"],
            }
            key = re.escape(json.dumps(r["model"]))
            model_meta = re.search(key + r":\{([^{}]{0,1000})\}", page)
            if model_meta:
                effort = re.search(r'effort:"([a-z]+)"', model_meta.group(1))
                if effort:
                    record["effort"] = effort.group(1)
            result.append(record)
        return {
            "url": url,
            "metric": "LiveBench, same release and task column",
            "rows": result,
        }
    raise ValueError("No recognizable LiveBench release table")


def reviewbench():
    rows = json.loads(fetch(REVIEWBENCH))["reviewerMetrics"]
    return {
        "url": REVIEWBENCH,
        "metric": "ReviewBench high-severity, balanced ranking; compare only the same harness",
        "rows": [
            {
                "model": r["name"],
                "configuration": r.get("configurationDisplayLabel"),
                "rank": r["rank"],
                "release": r.get("snapshotDate"),
            }
            for r in rows
        ],
    }


def write_cache(path, value):
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, delete=False) as f:
        json.dump(value, f)
    os.replace(f.name, path)


def cached(name, reader, now):
    path = CACHE / (name + ".json")
    previous = {}
    if path.exists():
        try:
            previous = json.loads(path.read_text())
        except (ValueError, OSError):
            pass
    if 0 <= now - previous.get("checked", 0) < INTERVAL:
        return previous
    try:
        data = reader()
        if not data.get("rows"):
            raise ValueError("Empty publisher results")
        result = {"checked": now, "fetched": now, **data}
    except (OSError, ValueError, KeyError, TypeError) as exc:
        result = {**previous, "checked": now, "error": str(exc)[:240]}
    write_cache(path, result)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("task", choices=["planning", "code-review", "other-review"])
    parser.add_argument(
        "--families", nargs="+", default=["gpt", "claude", "gemini", "codex"]
    )
    args = parser.parse_args()
    CACHE.mkdir(parents=True, exist_ok=True, mode=0o700)
    sources = {"LiveBench": livebench, "Arena": arena}
    if args.task == "code-review":
        sources["Arena-coding"] = lambda: arena("coding")
        sources["ReviewBench"] = reviewbench
    now = time.time()

    def read(item):
        name, reader = item
        value = cached(name, reader, now)
        rows = [
            r
            for r in value.get("rows", [])
            if any(f.lower() in r["model"].lower() for f in args.families)
        ]
        result = {
            k: v for k, v in value.items() if k not in {"rows", "checked", "fetched"}
        }
        if value.get("fetched"):
            result["fetched_utc"] = dt.datetime.fromtimestamp(
                value["fetched"], dt.timezone.utc
            ).isoformat()
        result["rows"] = rows
        return name, result

    with concurrent.futures.ThreadPoolExecutor(max_workers=len(sources)) as pool:
        print(json.dumps(dict(pool.map(read, sources.items())), ensure_ascii=False))


if __name__ == "__main__":
    main()
