# M3 headless commands and validation

The CLI branch builds on M2 at `d1262a0e2cefbc33c8e061894be8d15f5f85cbb7`. The two companion commits are local development branches named `milestone/client-m3`. They are outside the CLI pull request. Merging this client alone does not publish either protocol.

| Component | Tested source | Dependency |
| --- | --- | --- |
| WuMode-Hub | `c4e33ba0f6139b56f651baa445da81d5dc4179ce` | `board.history_events` and tagged `history_page=events` |
| WuMode-Deck | `259463b863814335c26a5ed0e26d44c641c2ad3b` | Signed Windows MSI, trusted host digest, `headless_protocol=1` |
| WuMode-Cli | M3 branch | New commands, bundled guides, migration checks and offline regression matrix |

## Scoped history

Supply the same device, project and session throughout.

```powershell
wumode --project $project history --recent 6 --ticket DEMO-3
wumode --project $project history --recent 6 --type progress --search "export" --since 2026-01-01T00:00:00Z
wumode --project $project history --recent 6 --type progress --search "export" --since 2026-01-01T00:00:00Z --cursor $cursor
```

A page has 1–25 items, default 6. Repeat all options with `context.next_cursor` until empty. Refresh from the beginning for newer events. Use `--expand` from the first page to include searchable text. The event sources are ticket edits, progress, result summaries and visible non-attachment project records. Other history sections, document revisions and sessions remain available through legacy JSON stdin. A missing capability returns `unsupported`. To inspect one known ticket on an older Hub, run `'{"ticket_key":"DEMO-3"}' | wumode --project $project history`. Never silently request all history.

## Approval and recovery

- `wumode guide owner` covers the separate Messenger inbox, maintenance, file storage and device groups. Use an interactive Windows console. The explicit `--tailnet` mode uses Hub's own owner-session checks. An Agent credential cannot become an owner session. Other owner decisions, including assistant policy, automation permissions, settings and charter changes, stay in the Hub owner interface.
- Messenger preference edits re-read the expected settings before and after the write. The existing Messenger endpoint does not expose a transactional compare-and-set. Concurrent changes during the final request remain possible. Storage uses the existing revision and server proof. It exposes a before-and-after check, without live byte progress. A missing response requires checking current state.
- `wumode deck status` reads installation diagnostics without launching the registered path. `deck trust` checks the default per-user MSI folder and signature and asks the owner to supply a trusted release digest. A new build needs a new trust decision. The standalone host is a bounded stdin session. A competing Desktop instance can prevent startup. Use `guide local-task` for attaching to an existing host and recovering an operation. Native approval dialogs can appear for sensitive actions. Waza playback and foreground-window binding still require Deck. Existing Hub Waza operations are unchanged.
- `guide local-cleanup` and `guide resources` describe native checks and readbacks. No permanent duplicate deletion, remote Docker management or arbitrary provider URL is exposed. Worktree plans have cursors. Cache operations and reversible file holds are separate native actions with individual receipts. Inspect actual state before any retry. Metadata-only scans cannot establish a digest-backed cleanup candidate.
- If only one companion is available, use capabilities on that target. Keep the original operation, project, device and request identifiers for reconciliation. Never replay a mutation on another host. Reverting the CLI does not undo an accepted request or restore a revoked grant.

## Reproduction

Run `go test ./... -count=1`, `go vet ./...`, and the following offline checks with the tokenizer vocabulary already cached.

```powershell
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/token_baseline.py --check
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/test_token_baseline.py
uv run --offline --no-project --with tiktoken==0.14.0 python scripts/m3_matrix.py
```

The matrix measures one bundled entry and command as input, one real offline help or guide response as output, elapsed time and the associated Go regression tests. Each row makes one local CLI call. This excludes live business payloads, Agent reasoning, hidden tool metadata and follow-up calls. No end-to-end Agent cost or success rate can be inferred from these numbers. For deployment acceptance, record actual Agent versions, requests, replies, latency, failures, recovery and missing fields separately.

One Windows run with `o200k_base` passed 12 of 12 offline rows. Times are observations, not thresholds. Input includes the entry skill and command. Output includes only the help or guide text. Independent tests check the functional paths, including failure handling.

| Scenario | Input tokens | Output tokens | Read ms |
| --- | ---: | ---: | ---: |
| Todo and calendar | 136 | 164 | 61 |
| Resume | 363 | 292 | 12 |
| Requirements | 363 | 456 | 12 |
| Completion | 363 | 531 | 12 |
| Memory | 175 | 258 | 12 |
| Ideas | 172 | 615 | 11 |
| Automation | 127 | 133 | 18 |
| Deck | 202 | 317 | 12 |
| Offline | 197 | 197 | 12 |
| Revocation | 197 | 748 | 12 |
| Compression | 364 | 803 | 11 |
| Upgrade | 197 | 30 | 11 |

Against M2, the separate fixed handoff fixture rose from 1,550 to 1,600 tokens and interrupted recovery from 962 to 1,012. The extra 50 tokens cover history routing and scoped fallback in the task entry. Locate remained at 463. On the available Hub, event paging returned `unsupported` and the existing scoped stdin lookup succeeded. Local MSI discovery reported `not_installed`.

Run the following inside the matching companion checkouts.

- Hub uses a disposable PostgreSQL 17 database with `WUMODE_TEST_POSTGRES` set for the test process. Run `go test ./internal/adapters/postgres -run '^TestHistoryEvents$' -count=1` and `go test ./cmd/core -run '^(TestOwnerSessions|Test.*[Cc]apabilit.*)$' -count=1`. The session suite needs its sibling fixture setup. Event tests cover 1,000 records, identical timestamps, new inserts, session-only records, changed projects, ticket filters and expansion.
- Deck on Windows requires the locked frontend build first. Run `npm ci` and `npm run build` in `desktop/ui`, then `cargo test --locked -p wumode-desktop --bin WuMode headless::` and `cargo test --locked -p wumode-core --lib -- service:: resident::tests::fixed_scope_release model_settings::connection::tests:: scan::saved::tests::` at the repository root.
- Local tests cover synthetic denial, stale identity, session expiry, lost responses and rollback. Full checks against a signed matching Deck, live owner writes, multiple live Agents and deployed companion builds are outstanding. No release, installation or deployment is part of this change.

### Windows Deck discovery

The versioned MSI registers only HKCU\Software\Witchup\WuMode042\Version. The CLI derives Programs\WuMode <version>\WuMode.exe under the Windows LocalAppData known folder. The preview registration is valid only in WuMode Preview. Conflicting registrations or malformed values prevent launch. Check the installed MSI if status reports incomplete. Signature verification and per-build digest enrollment still apply.
