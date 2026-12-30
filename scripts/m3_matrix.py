"""Offline CLIENT-027 regression matrix. No Agent, credentials or Hub connection."""
import json
import os
import subprocess
import tempfile
import time
from pathlib import Path

from token_baseline import ROOT, tokenizer

# One entry skill, one on-demand read, separately exercised functional checks.
CASES = {
    "todo": ("wumode-calendar", "calendar", 1000, "DailyAgenda SummarizeNextFiltersSortsAndLimits"),
    "resume": ("wumode-tasks", "resume", 2500, "PackFactsHandoff Resume"),
    "requirements": ("wumode-tasks", "requirements", None, "RequirementProtocol HistoryEvents"),
    "completion": ("wumode-tasks", "completion", None, "LifecycleStartNoteDoneAndExactMatch MissingCompletionDoesNotInventEvidence"),
    "memory": ("wumode-memory", "memory", 2000, "PackFactsLegacyMemory MemoryPointerOnlyAfterBinding"),
    "ideas": ("wumode-ideas", "ideas", 1500, "PackIdeaLimitsAndDrift IdeaDraft"),
    "automation": ("wumode-automation", "automation", None, "AutomationRequest OwnerGuard"),
    "deck": ("wumode-deck", "local-deck", None, "DeckReadAndRecovery DeckTypedRequests DeckStatusWithoutSession DailyDispatch"),
    "offline": ("wumode", "recovery", None, "DailyLostWrite OwnerStorage"),
    "revocation": ("wumode", "access", 1500, "RevokedProfileShadowsLegacyAccess OwnerHTTPS OwnerMessages OwnerPreferences"),
    "compression": ("wumode-tasks", "handoff", 2500, "CompactPack DeltaScope"),
    "upgrade": ("wumode", "skill", None, "RepairInterruptedSkillSync InventoryReadOnly"),
}


def run():
    codec = tokenizer()
    tests = {"Test" + name for *_, names in CASES.values() for name in names.split()}
    env = dict(os.environ, GOPROXY="off", GOTOOLCHAIN="local")
    with tempfile.TemporaryDirectory() as folder:
        binary = Path(folder) / "wumode.exe"
        subprocess.run(["go", "build", "-trimpath", "-o", binary, "./cmd/wumode"], cwd=ROOT, env=env, check=True)
        args = ["go", "test", "./cmd/wumode", "-count=1", "-json", "-run", "^(" + "|".join(sorted(tests)) + ")$"]
        proc = subprocess.run(args, cwd=ROOT, env=env, capture_output=True)
        results = {}
        for line in proc.stdout.splitlines():
            item = json.loads(line)
            if item.get("Test") in tests and item["Action"] in ("pass", "fail", "skip"):
                results[item["Test"]] = item["Action"]
        report = {"scope": "offline skill text, one CLI help/guide read per case, independent Go tests",
                  "agent_runs": 0, "hub_calls": 0, "encoding": codec.name, "cases": {}}
        success = proc.returncode == 0
        for name, (entry, topic, budget, checks) in CASES.items():
            src = ROOT / "cmd" / "wumode"
            path = src if entry == "wumode" else src / "skills" / entry
            cmd = ["help", "skill"] if topic == "skill" else ["guide", topic]
            text = (path / "SKILL.md").read_text(encoding="utf-8")
            cost = len(codec.encode_ordinary(text + "\nwumode " + " ".join(cmd)))
            start = time.perf_counter_ns()
            reply = subprocess.run([binary, *cmd], cwd=folder, env=env, capture_output=True, timeout=15)
            elapsed = (time.perf_counter_ns() - start) // 1_000_000
            size = len(codec.encode_ordinary(reply.stdout.decode("utf-8").replace("\r\n", "\n")))
            states = {c: results.get("Test" + c, "missing") for c in checks.split()}
            ok = reply.returncode == 0 and size > 0 and set(states.values()) == {"pass"}
            if budget is not None and size + cost > budget:
                ok = False
            report["cases"][name] = dict(input_tokens=cost, output_tokens=size, read_ms=elapsed,
                                          cli_calls=1, target=budget, tests=states, passed=ok)
            success &= ok
        report["passed"] = sum(row["passed"] for row in report["cases"].values())
        report["total"] = len(CASES)
        print(json.dumps(report, ensure_ascii=False, indent=2))
        return 0 if success else 1


if __name__ == "__main__":
    raise SystemExit(run())
