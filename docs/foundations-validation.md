# Project Foundations validation

Scope is the WuMode-Cli M5 branch. The client can be reviewed independently.
Keep opt-in features limited to evaluation until the matching Hub and signed Deck
versions are available. No production service, Memory repository, model or
installed profile was modified by these tests.

## Fixed inputs and results

On Windows, run `python scripts/foundations_trial.py` in the same environment as
[the token baseline](token-baseline.md). The default path is plain Brief on the
same binary. The second arm adds an intent. Both use the same synthetic project,
ticket and published objective, with no network. Alternating order across six
pairs reduces ordering bias. Each timing is an average over 100 in-process
projections and JSON encodes per batch to avoid sub-millisecond clock rounding.
The six batches repeat one fixture per scenario. They are not independent users.

Before reading the output, require the project ID, plus the ticket key for ticket
cases. Independently score the exact objective, numeric zero baseline and evidence
reference together. Both paths located the target in 6/6 batches in **each**
scenario. The three objective fields appeared together in 0/6 plain and 6/6 guided
batches per scenario. A plain response correctly leaves extra information out.
No answer labels enter a CLI request.

| Intent | Plain input / output | Guided input / output | Plain µs median (range) | Guided µs median (range) |
| --- | ---: | ---: | ---: | ---: |
| overview | 4 / 149 | 7 / 310 | 25.0 (20.0–26.2) | 60.2 (55.0–65.5) |
| idea | 4 / 149 | 7 / 321 | 24.1 (20.0–25.1) | 72.8 (65.1–107.6) |
| implement | 9 / 250 | 12 / 434 | 42.4 (35.0–45.9) | 95.2 (87.6–110.0) |
| debug | 9 / 250 | 12 / 437 | 44.2 (36.9–48.4) | 91.8 (83.7–97.5) |
| review | 9 / 250 | 12 / 436 | 44.0 (35.0–47.8) | 90.3 (90.0–95.7) |
| retro | 9 / 250 | 12 / 440 | 40.7 (35.0–50.2) | 92.8 (84.2–100.7) |

Counts use o200k_base for command text and JSON separately. Guided replies fit
the 300–800 fixture budget. They add 161–190 output tokens. Default commands
remain available. No agent was run. End-to-end time to a correct human result,
follow-up explanations, model input/output, real decision consistency, repeat
mistakes and unwanted tasks are unknown in every scenario. The replay times
exclude startup, transport, model work and user review.

## Earlier benchmarks

Compare `scripts/token-baseline.json` at CLIENT-002 (`12f238d`) with the focused
path in this PR. The historical benchmark loads the original full entries.
Use `python scripts/token_baseline.py --check` and `python scripts/m3_matrix.py`.
Neither benchmark estimates whole conversational spend.

| Fixture | Original | M3 focused | M5 focused | Reduction from original |
| --- | ---: | ---: | ---: | ---: |
| Locate work | 2354 | 463 | 463 | 80.3% |
| Handoff | 9278 | 1600 | 1587 | 82.9% |
| Interrupted work | 9296 | 1012 | 999 | 89.3% |
| Denial with access guidance | 2108 | 965 | 965 | 54.2% |

The denial case misses the 80–95% target. Keep the recovery and permission
instructions. Loading the entire M5 tasks guide would cost 6556 tokens in the
handoff fixture and 6574 in the interruption fixture. Load individual topics.

## Scenario evidence

- **Creation and publication.** The Hub optional editor and original quick path
  passed four simulated browser flows at 1440 and 320 pixels. Lost creation and
  draft responses were reconciled. Conflicts preserve edits. The isolated
  PostgreSQL tests `TestFoundationDraft` and `TestFoundations` separately check
  draft isolation, versioned publication and source matching. Agent suggestions
  require explicit import or manual input. No real model generation was tested.
- **Checkout and first read.** Existing init and next tests plus
  `TestSetupPreservesOwnerContent`, `TestSetupIdentityAndSuggestions` and
  `TestHookBriefFirst` cover empty and bound checkouts, wrong projects, owner
  content, stale plans, conflict markers and the short read-only hook.
  `TestIntentBrief` covers revoked, changed, conflicting and older sources.
  `TestInventoryReadOnly` and `TestOfficialMigration` cover local skill edits.
- **Handoff.** A real built client with two temporary sessions on a TLS test Hub
  returned identical published source references and outcome for project and
  ticket reads. The ticket also returned its verification rule. The session
  journey tests restart, claim ownership, receipt loss and revocation. Deck uses
  the same CLI interface. Its Rust projection and mocked Vue tests cover project,
  workspace and ticket mismatch, late replies, denial and disconnect. UI build,
  652 tests and 10 pattern pages at three desktop sizes passed. The patterns test
  the design system. No signed native cross-device handoff was exercised.
- **Learning.** Two matching reports and one explicit exception produced one
  review suggestion and a separate one-case result in a second session. Raw
  content stayed out of the comparison. `TestBusinessAccess` tests approval,
  version conflicts, duplicate writes and independent effect cases through
  regression. `TestMemoryWork` exercises feedback separately in an isolated
  store. No production lesson was adopted. The live client project's charter
  read previously returned 404, so shared guidance there remains unconfirmed.
- **Choice.** `TestSuggestionReplay` hides decisions from the selector and
  compares six deterministic cases with expected outcomes. It inspects the
  second candidate when the first is occupied or another has more dependents,
  investigates failed checks, waits for unavailable or stale work and labels a
  truncated sample. Six matched, zero mismatches. Two additional access/scope
  changes returned no content. The read-only fixture rejects unexpected actions.
  A live Client board read skipped active work and a blocked dependency. No
  inference of human agreement or authorization follows from this sample.

## Delivery and recovery

This is one client PR targeting main at `d387d65`. Client work includes 034,
036–038 and 040–042. Hub changes (032, 033, 035, 040 and 042) are local at
`7b119042968d36f794873724aa08c974d8933122`. Deck 039 is local at
`b660428d8ae73a7577cb0135e0d06b830b663125`, including the M3 host. Neither
companion has a PR or deployment in this delivery. The installed Deck executable
pin has not changed. No signed build, live cross-device trial, or managed
Memory publication is claimed.

For the Hub rerun `TestBusinessSessionCLI` with a disposable PostgreSQL URL
in `WUMODE_TEST_POSTGRES`, the absolute path to the freshly built client in
`WUMODE_TEST_BUSINESS_EXE`, and `WUMODE_TEST_FOUNDATIONS`,
`WUMODE_TEST_BUSINESS_PARITY` and `WUMODE_TEST_REVIEW` set to 1.
For Deck run the core Rust test `matching_brief_only`, desktop cargo check,
and the UI build, Vitest, patterns build and browser check.

If guidance is unavailable use plain Brief, overview and current ticket context.
Use ordinary next, individual review get and the original project editor. Skip
optional setup. Recover an uncertain write using the original receipt and key.
Stop dependent work on denial, stale identity or conflicting instructions.
Do not enable broader use until authorized companion rollout, signed-client
validation and an actual user trial resolve the open items.
