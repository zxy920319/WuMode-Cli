"""Count shipped skill text and synthetic Go responses. See docs/token-baseline.md."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from unittest.mock import patch

import tiktoken
import tiktoken.load

ROOT = Path(__file__).resolve().parents[1]
BASELINE = ROOT / "scripts" / "token-baseline.json"
ENTRY_LIMITS = {
    "wumode": 350, "wumode-project": 500, "wumode-tasks": 650,
    "ticket-rubric": 600, "wumode-ideas": 500, "wumode-memory": 500,
    "wumode-review": 400, "wumode-calendar": 400, "wumode-automation": 500,
    "wumode-deck": 500,
}
SCENARIOS = {
    "locate": ["wumode", "capabilities", "next"],
    "handoff": ["wumode", "wumode-tasks", "capabilities", "preview"],
    "interrupted": ["wumode", "wumode-tasks", "capabilities", "conflict"],
    "denied": ["wumode", "denied"],
}


def samples(root=ROOT):
    cmd = ["go", "test", "./cmd/wumode", "-run", "^TestTokenSamples$", "-count=1", "-v"]
    with tempfile.TemporaryDirectory() as tmp:
        if root != ROOT:
            fixture = Path("cmd/wumode/token_baseline_test.go")
            overlay = Path(tmp) / "samples.json"
            overlay.write_text(json.dumps({"Replace": {
                str(root / fixture): str(ROOT / fixture)}}), encoding="utf-8")
            cmd.insert(2, "-overlay=" + str(overlay))
        result = subprocess.run(cmd, cwd=root, stdout=subprocess.PIPE, encoding="utf-8",
                                env=dict(os.environ, GOPROXY="off", GOTOOLCHAIN="local"))
    if result.returncode:
        raise ValueError("Go fixtures failed. Run " + " ".join(cmd))
    replies = {}
    for line in result.stdout.splitlines():
        if line.startswith("TOKEN_SAMPLE "):
            _, name, raw = line.split(" ", 2)
            if name in replies:
                raise ValueError("duplicate sample " + name)
            replies[name] = raw
    return replies


def validate(replies):
    """Keep these expectations independent of the measured token budget."""
    data = {k: json.loads(v) for k, v in replies.items()}
    for name in ("work", "work-noise", "work-pair"):
        cold, warm = data[name], data[name + "-replay"]
        if (not cold.get("rules_id") or not warm.get("rules_present")
                or warm["rules_id"] != cold["rules_id"]):
            raise ValueError(f"{name} lost verified replay")
        for view in (cold, warm):
            expected = 2 if name == "work-pair" else 1
            if len(view["tickets"]) != expected:
                raise ValueError(f"{name} lost a ticket")
            for i, ticket in enumerate(view["tickets"], start=1):
                if f"Verify DEMO-{i} offline" not in ticket["text"]:
                    raise ValueError(f"{name} lost acceptance")
    catalog = data["capabilities"]
    context = catalog["context"]
    if (context["project_id"] != data["next"]["project_id"]
            or context["project_id"] != data["preview"]["basis"]["project_id"]
            or context["project_id"] != data["conflict"]["basis"]["project_id"]
            or not all((catalog["session_id"], catalog["device_id"], context["workspace_id"], context["actor_id"]))):
        raise ValueError("identity or project mismatch")
    ops = context["operations"]
    owner = ops["access.approve"]
    if (owner["status"] != "owner_required" or owner.get("entry") or
            owner["reason"] != "owner_only" or not owner["next"]):
        raise ValueError("owner confirmation lost")
    if ops["board.context"]["status"] != "conditional" or not ops["board.context"]["next"]:
        raise ValueError("context prerequisite lost")
    denied = data["denied"]
    if denied["status"] != "credential_inactive" or "Do not retry" not in denied["next"]:
        raise ValueError("revocation guidance lost")
    if [(t["key"], t["state"], t["row_version"]) for t in data["next"]["tickets"]] != [
            ("DEMO-3", "todo", 2), ("DEMO-2", "blocked", 3)]:
        raise ValueError("ticket selection changed")
    for name, state in [("preview", "complete"), ("conflict", "partial")]:
        r = data[name]
        if (r["status"] != state or r["basis"]["state"] != "blocked" or r["advice"] != "wait"
                or "导出尚未验证" not in r["payload"]
                or not {"requires_fresh_context", "no_egress", "preview_only"} <= set(r["restrictions"])):
            raise ValueError(name + " restrictions lost")
        refs = [r["sources"][i] for i in r["citations"]["ticket"] if type(i) is int and i >= 0]
        if not any((ref["object_id"], ref["version"], ref["locator"]) == ("b", "3", "ticket")
                   for ref in refs):
            raise ValueError(name + " lost the ticket source")
    conflict = data["conflict"]
    if ({"kind": "version", "reason": "source_changed"} not in conflict["conflicts"]
            or {"kind": "receipt", "reason": "unknown"} not in conflict["missing"]
            or {"kind": "evidence", "reason": "unavailable"} not in conflict["missing"]
            or "停止重试并对账" not in conflict["payload"]):
        raise ValueError("conflict or recovery guidance lost")


def tokenizer():
    # tiktoken checks the cached vocabulary digest before using it. Never fetch
    # a missing vocabulary implicitly during an offline benchmark.
    with patch.object(tiktoken.load, "read_file", side_effect=ValueError("warm the tokenizer cache first")):
        return tiktoken.get_encoding("o200k_base")


def measure(replies, root=ROOT):
    validate(replies)
    codec = tokenizer()

    def count(text):
        return len(codec.encode_ordinary(text))

    source = root / "cmd" / "wumode"
    entries = [source / "SKILL.md", *sorted((source / "skills").glob("*/SKILL.md"))]
    metadata, skills, guides = {}, {}, {}
    topics = {p.stem: count(p.read_text(encoding="utf-8"))
              for p in (source / "guides").glob("*.md")}
    for path in entries:
        name = path.parent.name
        text = path.read_text(encoding="utf-8")
        if not text.startswith("---\n") or "\n---\n" not in text:
            raise ValueError("missing front matter in " + name)
        metadata[name] = count(text.split("\n---\n", 1)[0][3:] + "\n")
        skills[name] = count(text)
        guide = path.with_name("guide.md")
        if guide.exists():
            body = guide.read_text(encoding="utf-8")
            guides[name] = count(body)
            for section in body.split("<!-- topic ")[1:]:
                topic, text = section.split(" -->", 1)
                if topic in topics:
                    raise ValueError("duplicate guide topic " + topic)
                topics[topic] = count(text.strip() + "\n")
    if skills.keys() != ENTRY_LIMITS.keys():
        raise ValueError("check the official skill inventory")
    for name, size in skills.items():
        if size > ENTRY_LIMITS[name]:
            raise ValueError(f"{name} exceeds entry budget by {size - ENTRY_LIMITS[name]}")
    raw = {name: count(text) for name, text in replies.items()}
    costs = {name: n + guides.get(name, 0) for name, n in skills.items()}
    totals = {name: sum(costs[k] if k in costs else raw[k] for k in parts)
              for name, parts in SCENARIOS.items()}
    focused = {
        "writing": skills["wumode-tasks"] + topics["decisions"] + topics["planning"],
        "execution": skills["wumode-tasks"] + topics["execution"] + raw["work"],
        "locate": totals["locate"],
        "handoff": skills["wumode-tasks"] + topics["handoff"] + raw["capabilities"] + raw["preview"],
        "interrupted": skills["wumode-tasks"] + topics["recovery"] + raw["capabilities"] + raw["conflict"],
        "denied": skills["wumode"] + topics["access"] + raw["denied"],
    }
    return {"schema": 3, "encoding": codec.name, "tiktoken": tiktoken.__version__,
            "topics": topics, "focused": focused,
            "metadata": metadata, "entries": skills, "guides": guides,
            "responses": raw, "scenarios": totals}


def compare(before, after):
    for field in ("schema", "encoding", "tiktoken"):
        if before[field] != after[field]:
            raise ValueError("incompatible " + field)
    for group in ("metadata", "entries", "guides", "responses", "scenarios", "topics", "focused"):
        old, new = before[group], after[group]
        for key in sorted(old.keys() | new.keys()):
            a, b = old.get(key), new.get(key)
            if a != b:
                yield f"{group}/{key}: {a} -> {b}"


def guard(before, after):
    """Report each hot-path increase separately. Never offset it with another saving."""
    for field in ("schema", "encoding", "tiktoken"):
        if before[field] != after[field]:
            raise ValueError("incompatible " + field)
    failures = []
    for group in ("metadata", "entries", "responses", "focused"):
        old, new = before[group], after[group]
        if old.keys() != new.keys():
            raise ValueError("sample inventory changed: " + group)
        for key in sorted(old):
            delta = new[key] - old[key]
            row = f"{group}/{key}: {old[key]} -> {new[key]} ({delta:+d})"
            print(row)
            if delta > 0:
                failures.append(row)
    if failures:
        raise ValueError("token growth: " + ", ".join(failures))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--compare", action="store_true", help="show changes against the checked-in snapshot")
    mode.add_argument("--check", action="store_true", help="also fail on count changes")
    mode.add_argument("--guard-from", type=Path, metavar="BASE", help="fail on growth against a clean base checkout")
    args = parser.parse_args()
    report = measure(samples())
    if args.guard_from is not None:
        base = args.guard_from.resolve(strict=True)
        if base == ROOT:
            raise ValueError("use a separate base checkout")
        guard(measure(samples(base), base), report)
        return 0
    if args.compare or args.check:
        differences = list(compare(json.loads(BASELINE.read_text(encoding="utf-8")), report))
        print("\n".join(differences) or "All counts match.")
        return int(args.check and bool(differences))
    print(json.dumps(report, indent=2, sort_keys=True))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (ValueError, KeyError, TypeError, IndexError, OSError) as exc:
        sys.exit(f"Token benchmark failed: {exc}")
