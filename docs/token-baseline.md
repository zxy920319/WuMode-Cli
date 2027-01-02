# Measure skill and response tokens

## Required maintenance

Every pull request runs **Context benchmark** on synthetic data. Check its
result on the current head before merging. Pushes run the safety and
repeatability tests too. No real tickets, login, private text or AI calls
are used. Live work reads remain separate.

Run `go test -count=1 -v ./cmd/wumode -run 'WorkExecution|WorkInventory'`
to inspect the cross-stage character counts. The replay discards a read,
repeats it, exercises denied and stale scheduling, verifies a single write
and checks a mixed review. Windows also uses a temporary encrypted profile
and a local TLS fixture to run the returned commands through start and
readback. Both paths fail on missing decisions or excess output. The
inventory test compares default and full responses in a temporary home.
Counts cover CLI output only. They cannot establish a reduction in a
host's whole conversation or measure which text an agent needed.

The PR job checks out its exact base commit and measures both trees with
the same Go fixture, Python counter and tokenizer. It compares each skill
entry and metadata block, response and focused workflow separately. It
includes cold and repeated work for a single ticket, tenfold irrelevant
growth and a mixed pair. A separate cold read checks repeated paragraphs
across publications. Writing adds decisions and planning to the task skill.
Execution adds the execution guide and one work read to that skill.
Any increase fails. A reduction passes only if
the facts, permissions, exceptions and replay checks still pass. Printed
rows show base, candidate and signed delta. A change to an unrelated
reference manual does not by itself increase a normal workflow budget.

The target branch automatically becomes the next comparison point. No
per-document budget or baseline refresh is needed. The checked-in snapshot
is a historical diagnostic only. If a check fails, reproduce the affected
row against a separate checkout of the base. Remove unnecessary output
and restore missing requirements. If required information or a new format
changes what is being measured, document the reason and review the test
change on both versions. Do not mask a failure by weakening the fixture.

After preparing dependencies as below in both trees, run
`python scripts/token_baseline.py --guard-from ../base-checkout`.
When changing work selection, delivery or source handling, also compare
the affected authorized live scenarios below and record limitations.
Keep real readings and project details out of public test data.

## Work reads

Run this separately from day-to-day work. Use an authorized project directory
or pass `--project SLUG`. Use the pinned tokenizer and warm cache described
below. Replace the sample numbers with an eligible leaf, two different kinds of
work, or a held pair. Keep the same executable, route and current session.

```sh
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/work_benchmark.py --client wumode 17 18
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/test_work_benchmark.py
```

The script counts complete UTF-8 stdout including JSON escapes and newlines
with o200k_base. It reports `work --full`, default `work`, and an in-memory
replay with `--present` separately. The signed delta compares default with
full for this build only. A stale digest must restore the default result.
Only original scope, description and ancestor goals or criteria may come
from the still-visible first read alongside the previously verified rules.
Changed or added lines on replay invalidate the sample. Identical ancestor
exclusions retain their source and may refer to the local exclusion.
Full mode includes original Memory import metadata. The default omits
machine timestamps and import identifiers after checking the source.
Re-reading full rules brackets the sample. Changed ticket facts, lost sources,
missing numbered principles, stale results and failed reads invalidate it.
Held tickets keep the original decision and skip replay when none are eligible.
Only counts leave the script. It does not claim, start, save source text,
call a model, estimate costs or instrument ordinary commands.

For release comparisons, build both revisions and measure the same work with
stable ticket state and access. Record the revisions separately. Compare the
old and new default reads, then the two replays. Do not count control reads
or combine overlapping batches. A real workflow claim also requires the same
verified outcome and the necessary inputs at each decision, including retries
and expansion. Tool output alone cannot establish that claim.

### Automatic selection

Each authorized read derives its outline from the current Markdown. Editing,
reordering or adding a document requires no registration, labels or client
change. Source digests still protect integrity and invalidate stale reuse.
The selector has no model calls, index to synchronize or business taxonomy.

An unambiguous heading tree and a lexical match to the leaf are required
before a section can be deferred. Matches use words and overlapping Han
character sequences. Existing labels, ancestor requirements, corrections and
dependency evidence can add context. The preamble, matched subtrees, parent
text, local heading references and detected constraints stay visible. A
missing reference, ambiguous structure or unclear request can leave the
entire source visible. Structured content with many obligations can cost
more than a manually scoped edition. Wording and implicit dependencies can
defeat lexical matching. Use `work --full` before acting on uncertainty.
Verification and input size limits still apply to the full sources.

Run `go test -count=1 -v -run 'Section|ScopeDoes' ./internal/core/contextpack`
for new domains, edits, mixed tickets, late restrictions and the tenfold
growth check. That check compares the actual selected ticket text and logs
serialized bytes. The live script above counts tokens. Neither measures
delivery to the model. Never copy private publication bodies into fixtures.

## Offline skill samples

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

Schema 3 adds the work samples and keeps whole-guide scenarios as a control. The `focused`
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
