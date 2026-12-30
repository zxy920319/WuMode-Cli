"""Count synthetic --intent JSON replies. No Hub, prompts or Agent calls."""
from pathlib import Path
import subprocess

import tiktoken

root = Path(__file__).resolve().parents[1]
samples = subprocess.run(
    ["go", "test", "./cmd/wumode", "-run", "^TestIntentBrief$", "-count=1", "-v"],
    cwd=root, stdout=subprocess.PIPE, encoding="utf-8", check=True,
)
codec = tiktoken.get_encoding("o200k_base")
counts = {}
for line in samples.stdout.splitlines():
    if "BRIEF_SAMPLE " not in line:
        continue
    intent, reply = line.split("BRIEF_SAMPLE ", 1)[1].split(" ", 1)
    if intent in counts:
        raise ValueError(f"duplicate sample {intent}")
    counts[intent] = len(codec.encode(reply))
if set(counts) != {"overview", "debug", "idea", "implement", "review", "retro"}:
    raise ValueError("missing intent fixture")
for name, tokens in sorted(counts.items()):
    print(f"{name} {tokens}")
if max(counts.values()) > 800:
    raise SystemExit("Investigate over-budget examples. Preserve required restrictions.")
