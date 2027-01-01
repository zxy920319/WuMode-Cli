"""Read-only, same-client full vs focused output. Never persist or print ticket data."""
import argparse
import json
import re
import subprocess
import sys
from collections import Counter

import tiktoken
from token_baseline import tokenizer

RULE = re.compile(r"^• (?:规则|已核验) \[(?:instruction|spec|charter)/")
# On verified replay only, the previous complete view supplies these fields.
# Local AC, exclusions, state, evidence and all other lines must still match.
HELD = re.compile(r"^• 要求 \[(?:(?:ancestor/\d+/)?(?:scope(?:\+description)?|description)|ancestor/\d+/(?:goal|ac/[^\]]+))\] ")


def facts(reply, include_rules=True):
    """Compare each ticket's effective facts even if shared indices move."""
    review = reply.get("review", {})
    shared = review.get("shared", [])
    tickets = []
    for ticket in review.get("tickets", []):
        lines = ticket["text"].split("\n")
        for index in ticket.get("uses", []):
            if not 1 <= index <= len(shared):
                raise ValueError("invalid shared reference")
            lines.append(shared[index - 1])
        sources = set()
        if include_rules:
            for line in lines:
                if RULE.match(line):
                    sources.add((line.split("]", 1)[0], line.rsplit(" (v", 1)[-1]))
                    # Preserve numbered rule identifiers without assuming a
                    # particular document's prefix or an upper bound.
                    sources.update(re.findall(r"(?<![\w-])[A-Z]{1,6}-?\d+(?![\w-])", line))
        if not include_rules and review.get("rules_present") and any(RULE.match(s) for s in lines):
            raise ValueError("unexpected rules on replay")
        tickets.append((ticket["key"], Counter(s for s in lines if not RULE.match(s)), sources))
    return (reply.get("stopped"), reply.get("after_review_if_allowed"),
            review.get("ancestors"), tickets)


def measure(read, codec, expected):
    def sample(*options):
        raw = read(*options).decode("utf-8")
        data = json.loads(raw)
        stopped = data.get("stopped", [])
        tickets = data.get("review", {}).get("tickets", [])
        if (len(stopped) + len(tickets) != expected or any("error" in s for s in stopped)
                or any(not t.get("text") for t in tickets)):
            raise ValueError("incomplete or failed read")
        return data, {"tokens": len(codec.encode_ordinary(raw)), "characters": len(raw)}

    full, baseline = sample("--full")
    current, cold = sample()
    if facts(full) != facts(current):
        raise ValueError("ticket facts changed")
    result = {"encoding": codec.name, "tiktoken": tiktoken.__version__,
              "unit": "work stdout", "full": baseline, "focused": cold,
              "delta_tokens": cold["tokens"] - baseline["tokens"]}
    if baseline["tokens"]:
        result["delta_percent"] = round(100 * result["delta_tokens"] / baseline["tokens"], 2)

    review = current.get("review", {})
    if review.get("tickets"):
        handle = review.get("rules_id", "")
        if not re.fullmatch("[a-f0-9]{32}", handle):
            raise ValueError("no reusable rules")
        # current remains in memory for the entire replay.
        again, warm = sample("--present", handle)
        checked = again.get("review", {})
        before, after = facts(current, False), facts(again, False)
        if (not checked.get("rules_present") or checked.get("rules_id") != handle
                or before[:3] != after[:3] or len(before[3]) != len(after[3])):
            raise ValueError("scope, facts or rules changed during replay")
        for (key, original, _), (other, replayed, _) in zip(before[3], after[3]):
            if (key != other or replayed - original
                    or any(not HELD.match(s) for s in original - replayed)):
                raise ValueError("unexpected ticket change during replay")
        result["replay"] = warm
        stale = ("0" if handle[0] != "0" else "1") + handle[1:]
        if sample("--present", stale)[0] != current:
            raise ValueError("stale handle did not restore the current view")
    if sample("--full")[0] != full:
        raise ValueError("source changed during measurement")
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--client", default="wumode")
    parser.add_argument("--project")
    parser.add_argument("numbers", nargs="+", type=int)
    args = parser.parse_args()
    if not 1 <= len(args.numbers) <= 16 or min(args.numbers) < 1 or len(set(args.numbers)) != len(args.numbers):
        parser.error("use 1–16 distinct positive ticket numbers")
    command = [args.client, "work"]
    if args.project:
        command.extend(["--project", args.project])

    def read(*options):
        p = subprocess.run([*command, *options, *map(str, args.numbers)],
                           stdin=subprocess.DEVNULL, capture_output=True, timeout=90)
        if p.returncode:
            raise ValueError("work failed or access denied")
        return p.stdout

    try:
        result = measure(read, tokenizer(), len(args.numbers))
    except (OSError, ValueError, KeyError, TypeError, subprocess.TimeoutExpired):
        print("No comparison. Check client, authorization, tokenizer cache and stable sources.",
              file=sys.stderr)
        return 1
    print(json.dumps(result, sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main())
