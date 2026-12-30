"""Compare synthetic CLI replies, never infer agent success or network times."""
import json
import os
import statistics
import subprocess

from token_baseline import ROOT, tokenizer

INTENTS = ("overview", "idea", "implement", "debug", "review", "retro")


def score(reply, intent):
    fields = reply["verified"]
    located = fields.get("project_id") == "00000000-0000-4000-8000-000000000001"
    if intent not in ("overview", "idea"):
        located = located and fields.get("ticket_key") == "OLD-17"
    objective = fields.get("objective", {})
    contribution = objective.get("first_contribution", {})
    complete = (objective.get("outcome") == "Fewer incorrect counts"
                and contribution.get("baseline") == 0
                and contribution.get("evidence") == "TestCounts")
    return located, complete


def run():
    codec = tokenizer()
    rows = {(name, guided): [] for name in INTENTS for guided in (False, True)}
    proc = subprocess.run(
        ["go", "test", "./cmd/wumode", "-count=1", "-v", "-run", "^TestIntentBrief$"],
        env=dict(os.environ, WUMODE_TEST_BRIEF_PAIRS="1", GOPROXY="off"),
        cwd=ROOT, capture_output=True, encoding="utf-8", check=True,
    )
    for line in proc.stdout.splitlines():
        if "PAIR_SAMPLE " not in line:
            continue
        name, flag, ns, raw = line.split("PAIR_SAMPLE ", 1)[1].split(" ", 3)
        if flag not in ("true", "false"):
            raise ValueError("invalid arm")
        guided = flag == "true"
        located, complete = score(json.loads(raw), name)
        if not located or complete != guided:
            raise ValueError("fixture changed, inspect " + name)
        command = "wumode brief"
        if name not in ("overview", "idea"):
            command += " --ticket OLD-17"
        if guided:
            command += " --intent " + name
        rows[name, guided].append((int(ns), len(codec.encode_ordinary(command)),
                                  len(codec.encode_ordinary(raw)), located, complete))
    print("intent guided samples input output located outcome median_us min_us max_us")
    for (name, guided), group in rows.items():
        if len(group) != 6 or len({r[1:3] for r in group}) != 1:
            raise ValueError("missing or unstable fixture " + name)
        times, inputs, outputs, located, complete = zip(*group)
        if guided and not 300 <= outputs[0] <= 800:
            raise ValueError("inspect budget for " + name)
        print(name, int(guided), len(group), inputs[0], outputs[0], sum(located),
              sum(complete), *(round(f(times) / 1000, 1)
                               for f in (statistics.median, min, max)))


if __name__ == "__main__":
    run()
