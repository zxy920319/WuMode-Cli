"""Offline M5.1 output comparison. No profiles, Hub traffic or agent runs."""
import json
import os
import subprocess

from token_baseline import ROOT, tokenizer


def main():
    codec = tokenizer()
    run = subprocess.run(
        ["go", "test", "./cmd/wumode", "-count=1", "-v", "-run",
         "^(TestIntentBrief|TestSuggestionReplay|TestFocusedResume)$"],
        cwd=ROOT, env=dict(os.environ, GOPROXY="off"), check=True,
        capture_output=True, encoding="utf-8",
    )
    pairs = {}
    for line in run.stdout.splitlines():
        if "FOCUS_SAMPLE " not in line:
            continue
        name, mode, text = line.split("FOCUS_SAMPLE ", 1)[1].split(" ", 2)
        pairs.setdefault(name, {})[mode] = (json.loads(text), len(codec.encode_ordinary(text)))
    if set(pairs) != {"brief", "resume", "suggest"}:
        raise ValueError("Missing or unexpected fixture")
    for name in sorted(pairs):
        original, before = pairs[name]["json"]
        compact, after = pairs[name]["compact"]
        if name == "brief":
            for key in ("project_id", "ticket_key", "goal", "objective", "owner", "row_version"):
                if original["verified"][key] != compact["verified"][key]:
                    raise ValueError(key)
        if name == "suggest":
            if len(compact["candidates"]) > 3 or not compact["limited"]:
                raise ValueError("Missing sample limit")
            for key in ("action", "choice"):
                if original[key] != compact[key]:
                    raise ValueError(key)
        if after >= before:
            raise ValueError("Inspect size regression in " + name)
        print(name, before, after, f"{100 * (1 - after / before):.1f}%")


if __name__ == "__main__":
    main()
