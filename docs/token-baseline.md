# Measure skill and response tokens

Use the same inputs on both revisions. The benchmark reads bundled Markdown
and runs one Go test with synthetic data. It requires no user profile, Hub,
Deck, or model. Production output and protocol limits stay unchanged.

## Prepare once

Install the Go toolchain from `go.mod`, Python 3.10+ and uv. While online,
cache the Go dependencies, Python package and public vocabulary.

```sh
go mod download
uv run --no-project --with tiktoken==0.14.0 python -c "import tiktoken; tiktoken.get_encoding('o200k_base')"
```

## Run offline

Run from the checkout root with the same Python environment and cache.
The benchmark disables Go module downloads and refuses a tokenizer cache miss.

```sh
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/token_baseline.py
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/token_baseline.py --compare
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/token_baseline.py --check
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/test_token_baseline.py -v
```

The first command prints counts. Compare lists changes by item against
[`scripts/token-baseline.json`](../scripts/token-baseline.json). Check also exits
nonzero for any count change, including an improvement. Review intentional
changes before replacing the snapshot. All modes fail if a required safety
signal disappears or the sample generator fails. Compare only reports made
with the same schema and tokenizer. Bump the schema when changing sample
meaning or scenario composition.

## Read the numbers

The initial skill source is revision `10b1e82`. Text uses LF line endings.
Metadata counts the text inside the front matter delimiters. Entries count
the whole SKILL.md, including that metadata. Guides count separate guide.md
files. Each response counts a compact JSON line without the trailing newline.
Scenario totals add the following independent reads once each.

| Scenario | Skills including their guides | Synthetic responses |
|---|---|---|
| locate | wumode | capabilities, next |
| handoff | wumode, wumode-tasks | capabilities, preview |
| interrupted | wumode, wumode-tasks | capabilities, conflict |
| denied | wumode | denied |

Schema 2 keeps those whole-guide scenarios as a control. The `focused`
group measures individual topic reads. Locate is unchanged. Handoff and
interrupted use the tasks entry plus the handoff or recovery topic and
the same responses. Denied includes the access topic and the base entry.
The benchmark checks the ten entry budgets, including their metadata.
Use the snapshot from #49 for historical schema 1 counts. Compare individual
unchanged inputs across versions, keeping the two scenario definitions separate.

The Go fixture exercises capability validation, ticket selection, access
failure and preview compilation. It uses three operations and three tickets.
Real projects vary in size. Keep live observations separate from the fixed
fixture and record only aggregate counts in authorized project evidence.
These estimates exclude chat framing, cache effects, reasoning, tool inputs
and unrelated project text. Context pack budget units count Unicode code
points. They cannot be used directly as tokenizer counts.

For a candidate revision, inspect both the changed rows and the shorter
but unsafe counterexamples in the Python tests. The checks cover selected
invariants such as owner confirmation, source references, conflicts and
unknown writes. Run the normal Go suite and authorized end-to-end scenarios
separately before drawing conclusions about behavioral parity.
