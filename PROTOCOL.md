# Protocol boundary

WuMode client is a client. Hub owns request validation, authorization, and stored state.

The CLI sends the same `/remote/v1/` HTTPS contract Hub already accepts:

- `WuMode-Version: 1` and `WuMode-Native`, with `Witchup-Version: 1` and `Witchup-Native` still sent only as compatibility and still accepted on read
- project and native session fields added by the CLI
- existing device grants and DPAPI profiles
- Desktop `/remote/v1/desktop/` operations from `internal/desktop`

This repository vendors the client-facing types so `go test` and `go build` do not import Hub. A copied type is a compatibility snapshot, not a second protocol authority. If Hub and this snapshot disagree, Hub is correct and the client copy must be updated.

The Hub Docker journey in `cmd/wumode/remote_windows_test.go` compiles Hub `cmd/core` from `WUMODE_TEST_HUB_ROOT`. The previous `WITCHUP_TEST_HUB_ROOT` name is still accepted. Run it from this repository only when that Hub fixture is available.

## Capability discovery

`wumode capabilities` takes no input. It uses the existing checkout or explicit
device/project selection. It does not pair, pick up grants, update the slug cache,
record execution state or retry a refusal under a different identity.

1. Read `status` and check the selected device and project. Only a Hub with
   `context.capabilities_version: 1` receives the second request.
2. Send `{"kind":"capabilities"}` to `manage` with the usual project and native
   session metadata and no idempotency key. Verify the same session, device,
   workspace and project before returning any operations.
3. On success, consume `session_id`, `device_id` and `context`. The latter contains
   `protocol_version: 1`, `workspace_id`, `project_id`, `actor_id` and `operations`,
   keyed by operation name. Each operation has a `target` (workspace or project)
   and a `status`. Use `entry` as a route description when present. Do not execute
   it as shell code. Every non-available operation includes a `reason` and `next`.

| Operation status | Meaning |
| --- | --- |
| `available` | The current identity has the indicated entry. Hub authorizes the actual request again. |
| `denied` | The entry exists but the current identity lacks a required right. |
| `unsupported` | This operation has no Agent entry. |
| `owner_required` | The owner must decide or perform the action. |
| `conditional` | Check the target's state or other business prerequisites. |

For a failed query, the CLI exits 1 and writes only `status` and `next` to stdout.
`unauthorized` covers an unknown credential or a denied grant. Hub may explicitly
identify a revoked, expired or ended credential as `credential_inactive`.
`offline` indicates a failed connection, `unavailable` a service error and
`unsupported` a missing protocol. `target_mismatch` indicates inconsistent targets.
`unconfigured`, `unresolved` and `invalid_response` indicate missing local setup,
ambiguous discovery and malformed responses respectively. Run
`wumode projects --diagnostics` to check routes without picking up grants.

On Windows, run `go test ./cmd/wumode -run TestCapabilities -count=1 -v` for
a TLS fixture with isolated profiles. Set `WUMODE_TEST_CLIENT_EXE` to an absolute
binary path to exercise the compiled command and print a sample report.

## Business sessions and project pickup

Keep the native session identity and explicit project prefix on each call.
`projects --access` shows `business_access` and `workspace_id` from live status.
A managed device alias cannot replace the original device of an execution.
A current WuMode project slot shadows older Witchup copies even when revoked.

For `manage` with `kind=create_project`, successful creation and subsequent
credential pickup are tracked separately. The response adds `project_access`
with `project_id`, `status` and `next`. Only `verified` means the new project's
profile was read back on the same workspace and device. An interruption may
return `pending`. Check the original project's status, then use `sync-access`
there. A legacy grant yields `check_grant`. Never resubmit creation with a new
request ID to repair pickup. Select the new UUID explicitly before writing.

For Hub receipt version 1 and live business access, the client authenticates
pickup using its existing device profile and native session. After saving
the returned profiles locally under DPAPI, it verifies the routes and sends
the receipt ID back. If interrupted, repeat on the original project to
recover the outstanding delivery. On denial stop. Resuming a conversation
does not transfer ticket ownership. Follow the continuation protocol for
a specific eligible execution.

A lost create reply gets one replay with the identical request key and
object ID after verifying the original device, session and workspace.
With no pending access, sync returns zero counts without exchanging secrets.
For business receipts, the client validates the new profile against the
workspace, device, actor, project UUID and live `board.overview` capability
before publishing it. The saved route is verified before acknowledgment.
A lost acknowledgment triggers a source status check. Target mismatch or
inactive credentials stop pickup. Do not retry under a different identity.

## Local checkout controls for Deck (WI-151)

Use `projects --access-read-only` for refresh. The live route rows include
`access_pending` and do not consume receipts. Check `projects --diagnostics`
before interpreting an empty list. Use `init --show-binding` in the selected
root to read its direct local binding (`bound` or `unbound`). Unsafe, invalid,
legacy or inherited bindings fail with `invalid_config`.

After user confirmation, prefix the following commands with the selected
device (if required) and explicit project matching `--project-id`.

- `init --non-interactive --project-id NEW` creates a new binding.
- Add `--relink --expected-project-id OLD` to replace the reviewed binding.
- `init --non-interactive --unlink --project-id OLD` removes only the
  matching checkout config. It does not revoke access in Hub.

Refresh on `binding_changed` or `binding_exists`. Relink and unlink stop if
recorded work is active or cannot be verified. No binding command performs
credential pickup.

## Business operations

Choose an operation with a `manage business <operation>` entry in the live
catalog. Use `wumode [--device DEVICE] --project PROJECT business <operation>`
in the current session. Device selection follows `projects --access`. Read
`status` and `capabilities` on the same target. Legacy clients with generic
`manage` support may send the wire envelope below to a compatible Hub.
Never infer access from the catalog alone. Each request checks current
credentials, target and native product constraints.

The CLI accepts one object on stdin. Use `{}` for a read without filters.
For writes, generate the UUID before sending and keep it for reconciliation.
The following example renames a calendar entry at its observed version.

```json
{"request_id":"<write UUID>","input":{"ID":"<entry UUID>","Version":4,"Title":"Review"}}
```

For `business calendar.personal.rename` the corresponding `manage` body is

```json
{"kind":"business","request_id":"<write UUID>","task":{"operation":"calendar.personal.rename","input":{"ID":"<entry UUID>","Version":4,"Title":"Review"}}}
```

The CLI supplies the project and native session from the protected profile.
Do not place actor or project IDs in `input`. Reads omit the write key.
The CLI preserves `context`, `session_id` and `device_id` and echoes the key
for writes. Re-read the product object to check the resulting version.

| Operation | Input and readback |
| --- | --- |
| `workspace.records`, `workspace.project_get`, `workspace.timeline` | Read the selected project's records, project settings or timeline. |
| `reviews.get`, `reviews.list` | Pass `input.Ticket` as a ticket UUID for the first, or read the whole project with the second. |
| `board.stream` | Pass `{}`. Each response is the full project snapshot of `{ticket_key,id,state,row_version}`. Compare each ticket by ID and its own version. No `After` cursor. |
| `calendar.personal.agenda` | Supply `input.From` as YYYY-MM-DD and optionally `Days` from 1 to 42. For edits preserve `ID` and `Version` plus `Occurrence` and `SlotVersion` where applicable. Calendar `Project` is a placement boolean. |
| `calendar.personal.due` | Only changes a ticket in the selected project. Use its ID and current ticket version. |
| `assistant.answerDevelopment`, `assistant.controlDevelopment`, `assistant.cancelDevelopment` | Set `input.RequestID` to the original dispatch ID. Use a distinct outer `request_id` per write. |

### Direct writes and recovery

Workspace access covers repository binding, reviews, development dispatch,
record updates and calendar notifications. Submit the requested operation
directly. Keep the selected device, provider, project and current versions.
Record only actual user decisions. Do not grant new access or enable a
disconnected integration. On uncertain delivery, read back the target and
retry only the identical input and request_id in the original session.
Stop on denial or revocation. Never open owner routes for these operations.

For example, use `business workspace.bind` with the following stdin.

```json
{"request_id":"<UUID>","input":{"ID":"<UUID>","Name":"id:4711"}}
```

Verify the binding with `overview`. A 409 requires checking the current
target and version. A legacy intermediate response is an error. Reconcile
the target before continuing after a Hub upgrade.

On Windows, `go test -count=1 ./cmd/wumode -run TestBusiness` exercises the
envelope, retry behavior and a local HTTPS server with an isolated DPAPI
profile. Set `WUMODE_TEST_CLIENT_EXE` to an absolute path for the compiled CLI.

## Optional Codex activity on Windows

A trusted, project-specific command hook may pipe its JSON directly to
`wumode --device DEVICE_UUID --project PROJECT_UUID activity codex`.
Use an existing project grant with execution reporting enabled. The native
session UUID comes from stdin and must agree with any explicit session
and CODEX_THREAD_ID. The hook does not grant access or install itself.
Keep the existing session-start project binding separate.

Only lifecycle kinds and opaque turn, child or call aliases enter the
activity queue. Input is limited to 2 MiB. A SessionStart starts a new
generation. Submission records contact only. A model request or tool
callback signals work, PermissionRequest signals approval, Stop and
Interrupt stop a round, and SessionEnd ends the observation. Activity
expires after 60 seconds without a new signal. Never infer task completion.

Use the same device and project with `--session SESSION_UUID` and
`activity status` for last local observation, last accepted receipt,
sequence and pending count. Zero timestamps mean no evidence. An empty
hook response does not imply delivery. The DPAPI journal holds up to 512
pending records per grant and session. The hook prioritizes the current
event and attempts one older event on success. Run `activity sync` to
retry remaining events with their original IDs. This sends only
`activity_observe` requests and stops at the first unconfirmed receipt.
A new grant cannot replay a previous grant's queue. No business commands
are retried. Re-enable collection only after resolving an access denial.

## Workspace prompts and combos

Run `wumode capabilities` and check `waza.list` and `combo.save` for the
intended device and project. A legacy grant with every project scope still
needs explicit workspace business access. Use the same CLI prefix and send
one JSON object on stdin to `wumode manage`. Read results from `context`.

```json
{"kind":"waza","task":{"kind":"list","query":"","offset":0}}
{"kind":"waza","task":{"kind":"get","id":"<prompt UUID>"}}
{"kind":"waza","request_id":"<new UUID>","task":{"kind":"save","id":"<new prompt UUID>","title":"Review","body":"Review this draft.","version":0}}
{"kind":"combo","request_id":"<new UUID>","task":{"kind":"save","id":"<combo UUID>","title":"Review cycle","steps":["<first prompt UUID>","<second prompt UUID>"],"version":0}}
{"kind":"combo","task":{"kind":"get","id":"<combo UUID>"}}
{"kind":"combo","request_id":"<new UUID>","task":{"kind":"delete","id":"<combo UUID>","version":1}}
```

Replace placeholders with actual UUIDs. List either library in pages of 25.
Increase offset by 25 until the returned array is shorter. Search matches
titles and, for prompts, the full body without regard to case. Use
`waza choices` (task kind `choices`) for the title and ID index.
Read all pages before deduplication. Reuse an existing ID when the intended
text already exists. Save the full updated record with its current version,
including the full ordered ID list for a combo. Get the record again to
verify text and order. A combo get expands each reference to its latest
version. Publishing an automation pins a separate snapshot.

Use delete with the current version for either kind. Removing a combo keeps
the prompts. A referenced prompt cannot be removed (422). A stale version,
missing step or reused key with a different payload yields 409. Refresh
before editing. Retry a lost response with the same project, session,
request ID and payload. After a session or project change, reconcile by ID
first. An expired or revoked credential cannot replay a receipt. No browser
cookie or Owner impersonation is used.

## Vault on Windows

Use `wumode [--device DEVICE_UUID] --project PROJECT_UUID vault status` with
the same device choice as `projects --access`. Use the same prefix for each
subcommand below. The CLI checks live Hub authorization on every invocation.
Only `business_access: true` on a unified device enables cross-session history
and profile preparation. A project grant alone is insufficient.

- `vault prepare` is an explicit local write for Vault 0.0.8. For the verified
  device and origin it creates missing directories and a hard link to the
  existing DPAPI-protected Vault product file under the old Witchup product
  path in the current user's application data. Separate device profiles use
  the corresponding device subdirectory. The link survives removal of one
  filename. Disconnect or revoke in Hub to invalidate the credential. This
  command never copies the Hub credential, replaces a conflicting file,
  selects a directory, or grants access. System-trusted HTTPS is required.
  Check `vault hub_status` before connecting an unbound local installation.
- `vault status` returns the project, registration and heartbeat. For
  `not_connected`, check the local binding. For `device_offline`, start Vault.
  For `resource_unavailable`, check the project, Codex, local directory and
  supported text file. For `disconnected` or access denial, stop. A ready
  connection still requires local checks on every file.
- `vault dispatch` accepts one JSON object on stdin. The task must be in
  todo or in progress. Use separate fresh UUIDs for the request and run.
  This sends the path and prompt to Hub. The local Vault process may send
  the prompt and file to its configured model provider.

  ```json
  {"request_id":"REQUEST_UUID","object_id":"RUN_UUID","ticket_id":"TICKET_UUID","task":{"Device":"DEVICE_UUID","File":"notes/guide.md","Prompt":"Summarize","Action":"read"}}
  ```
- `vault history TICKET_UUID [RUN_UUID]` reads the last 50 matching runs
  from this project and registration, including earlier chats. A queued
  receipt only acknowledges Hub acceptance. Check device events for
  completion and read the answer locally. No file contents or prompt are
  included in history.
- `vault control` takes `{"request_id":"NEW_UUID","object_id":"RUN_UUID","source":"stop"}`
  on stdin. Supported controls are `pause`, `resume` and `stop`. An accepted
  control or disconnected device cannot confirm a local process exited.

After uncertain delivery, reconcile by run UUID first. Retry unchanged
input with the original session, request UUID and run UUID. Never generate
a replacement ID just because connectivity was lost. Do not retry revoked
access with a cached profile or a different identity.

## Context preview

The local compile-context command accepts one UTF-8 JSON object at most
16 KiB, with exactly one ticket_key or ticket_id. Optional device and
project flags precede the command. Modes are pointer, preview (default),
full and [delta](#local-context-baselines). Purpose
defaults to handoff and may also be review, resume or recovery. Audience
is self. Format is markdown or json. budget_units counts rendered Unicode
code points from 512 to 128000. The default is 64000 for full and 32000
for preview, pointer and delta output. Preserve explicit limits. The envelope is capped
at 2 MiB. No model is invoked.
Linked Ideas and [Memory recall](docs/context-recall.md) are read-only.
Memory defaults to optional. Use off to skip Memory, or required to fail
if it is unavailable. All Memory reads require independent access on the
current device. When `include_shared` is absent, only the applicable charter
can be read from shared Memory. Ordinary search and expansion stay scoped
to the project. Explicit false excludes even that charter. Explicit true
allows authorized shared retrieval. Memory off takes precedence. Missing
mandatory policy limits the reader to preview.

Run `wumode compile-context --help` without a profile. Example stdin for
`wumode --project PROJECT_UUID compile-context` follows.

```json
{"ticket_key":"OLD-17","mode":"full","purpose":"handoff","format":"json"}
```

Omit `mode` for a compact preview. Inspect gaps before relying on any
report. With no separate Goal the compiler labels the title as background
and cites `ticket/title`. This does not fill the ticket's Goal field or
remove a requirement for parent acceptance criteria.

Full mode requires current evidence access and versioned Hub facts. The
adapter checks `context_facts_v1` and the advertised operations. It reads
`context-facts` against the requested ticket, snapshot and row version,
then verifies `basis.facts_revision` again. Progress may change that revision
without changing the snapshot. For a done ticket the reader checks the
authorized `evidence.Outcomes` separately. The facts revision alone does
not cover all receipts or additional repository references. A change to
either source invalidates the combined read.

For active or blocked work, an omitted current progress report can be
expanded from `context.latest_progress` only when its digest and snapshot
match the current fact. The reader keeps one filtered `facts/progress`
block. A completed ticket can include a filtered `receipt/0` from the
latest `evidence.Outcomes[0]` when its ID matches a recorded completion.
If that match fails, the reader does not substitute an older receipt.

For an omitted historical agent report on active or blocked work, the reader
may retain a leading PR, main or master branch and commit as a historical
hint in the same optional block. This requires a matching digest, no
conflicting snapshot and a reference that survives redaction. The rest of
the report stays omitted. The hint cannot fill a missing current source.

When a parent closure lacks structured merges, the reader can highlight
the last pair in each ordered acceptance list such as
`Core #39/21 依次为 aaaaaaa、bbbbbbb。` It preserves the original
receipt, including any earlier pilot versions. A repeated repository or
unequal pair counts in recognized lists suppress the highlight. List order
alone does not establish a repository's current head or deployment.

Read progress and completion summaries as reports. Keep historical outcomes
separate. Trace each additional repository's PR and commit, and any basis
for closing a parent, back to its receipt. A receipt cannot establish a
current deployment. Use the original `context` and `evidence` commands to
inspect details within the same authorization.

Full mode fails if required current sources are missing or conflicting.
There is no automatic downgrade. A successful
Memory query with no hits records that gap and can still yield a full package.

Blocks `handoff/1` through `handoff/7` cover the goal, motivation, decisions,
rejected options and reasons, verified results, open work and next step.
For each block, resolve `citations[block_id]` as zero-based indices into
`sources`. Each entry identifies a source, object_id, version and locator.
Keep failures and historical evidence distinct. An unknown answer names
the evidence gap. Package completeness does not imply ticket completion.

The adapter reuses remote v1 status, advertised capabilities and context,
including immutable publication pages. It pins the ticket UUID and rechecks
versions and access before returning. One whole retry is allowed on drift.
Compilation is local. No execution journal, grant pickup or
configuration update is performed. Prefer an explicit project when multiple
registrations exist. Do not forward the package. Recipients resolve the
minimal pointer under their own permissions.

Read status, missing, conflicts, omitted, restrictions and sources in the
JSON envelope. Errors contain no ticket text. Reading never sends `ack`,
transfers ownership or authorizes work. Recheck live context before acting.

| Exit | Result | Recovery |
|---|---|---|
| 0 | Complete response | Check mode and restrictions, including preview_only. |
| 2 | Invalid input | Check the JSON object and supply exactly one ticket identifier. |
| 3 | Access denied | Stop and check the same device, session and project. |
| 4 | Source changed | Refresh context, compare versions and compile again. |
| 5 | Required blocks exceed budget | Increase budget_units within the limit. |
| 6 | Source unavailable | Restore the source. For diagnostics, explicitly request `"mode":"preview"`. |
| 7 | Partial response | Inspect gaps before relying on any answer. |
| 8 | Unsupported mode, version, invalid data or baseline_required | Check versions and input. For baseline_required, read a fresh full handoff. |

On a Hub without the facts capability, explicitly request preview when
supported. If the CLI or Hub lacks the required read protocol, use the
existing `context` and `history` commands under the same authorization.
Identify any unavailable evidence. A legacy preview cannot establish a full
handoff.

The portable fixtures originate at WuMode-Hub 437a60a. The basis also
supports optional idea_versions, memory_commit and memory_snapshot. To
check compatibility compare internal/core/contextpack in both repositories and run
go test ./internal/core/contextpack ./cmd/wumode. The Windows journey uses
a disposable TLS test service and temporary profile. Set WUMODE_TEST_CLIENT_EXE
to the absolute test executable to exercise the process exit codes.

## Local context baselines

A baseline is a local reference to a full result the user explicitly marked
as viewed. `compile-context` never creates or advances one. The two
`context-baseline` operations affect only the local manifest store. There
is no corresponding Hub write or acknowledgement.

| Command | Standard input | Success |
|---|---|---|
| `wumode --project PROJECT_UUID context-baseline save` | Repeat the full request, adding `viewed_content_id` from the viewed result's `content_id`. | `{"baseline_id":"<UUID>"}` |
| `wumode --project PROJECT_UUID compile-context` | Use `"mode":"delta"`, the saved `baseline_id` and `"context_present":true`. | Package with `mode` equal to `delta` and changes visible under current authorization. |
| `wumode context-baseline forget` | Only `{"baseline_id":"<UUID>"}`. No connection required. | `{"forgotten":true}` |

Use the same device prefix when required for online reads. Save recompiles
the full request and checks the content ID. A mismatch returns
`source_changed` (exit 4). Have the user review the current handoff before
marking it viewed. A failed or partial read cannot replace a baseline.
If Windows denies directory creation or local protection is unavailable,
save returns `baseline_required` (exit 8) without a baseline ID. No plaintext
fallback is allowed. Full reads remain available with current authorization.

Delta requires the same ticket, project, device, identity, session, purpose,
policy, `include_shared` and `memory` settings. Only assert `context_present`
when the reader still has the original context. An absent, expired, forgotten
or mismatched baseline, or missing confirmation of the original context,
requires a full read (`baseline_required`, exit 8). Access denial (exit 3)
stops the read. Never switch profiles to retrieve lost material.

With Memory enabled, automatic charter access is a distinct baseline scope
from explicit true or false. A baseline saved with an earlier client's
default of false cannot be reused under the new automatic setting. Read
the current full handoff, obtain explicit confirmation that the user has
viewed it and save a new baseline. Explicit true, explicit false and
`"memory":"off"` retain their previous bindings.

Delta first recompiles authorized full input with a ceiling of 128000 Unicode
code points. The caller's `budget_units` applies separately to the rendered
delta. A budget shortfall returns exit 5. The comparison uses stable logical
keys for the current authorized material. It cannot recover original text or
pointer content from the stored digests.

| Block state | Meaning |
|---|---|
| `added` | Newly visible in this comparison. It might have existed before. |
| `changed` | The same logical item has changed. Check its current references and related evidence. |
| `withdrawn` | A currently visible source explicitly records withdrawal. Stop relying on the item. |
| `unknown` | The old selection cannot be matched or a retrieved passage changed. Read the current full context. |

Unmatched old items and changed Memory selections yield `"status":"partial"`,
exit 7 and a comparison gap. A missing match does not reveal the former
identifier or text. Ranking, budget omissions and chunk boundaries alone
cannot establish withdrawal. A change to one acceptance criterion does
not invalidate unrelated criteria or authorize repeating work.

Windows protects local manifests with DPAPI. Keep up to three per ticket.
Each expires after seven days. Expired records are rejected on read and
pruned on a subsequent save. The manifest contains a random ID, time, binding
digest, hashed keys and digests. It stores no source text or prompts. If
protection is unavailable, persistence is disabled. See the [PowerShell
walkthrough](README.md#check-what-changed-in-the-same-session) for an
explicit save, comparison and offline removal.

## Context Mode v1

Check `business assistant.list` for a `context_modes` entry such as
`review.local.clean` or `develop.codex.native`. A missing key means
unavailable. Never retry by dropping the mode. Omission retains legacy behavior.

Send `context_mode` inside `input` to `business assistant.review` or
`business assistant.develop`. Keep the existing lease, snapshot, project,
provider confirmation and write ID rules. Example for local text review

```json
{"request_id":"<new UUID>","input":{"DeviceID":"<device>","LeaseID":"<lease>","TicketID":"<ticket>","SnapshotID":"<snapshot>","context_mode":"clean","clean_brief":"Review the user goal and success criteria for exporting a monthly report."}}
```

Clean takes a separate neutral brief. Normal compiles the allowed fields
for the destination. Native starts with a locator or title and lets the
agent choose what to read. The latter two omit `clean_brief`.
For development also include the current `TicketVersion` and `Agent`.

Read `business assistant.history` with `{"input":{"TicketID":"<ticket>"}}`.
Match the request ID and snapshot. `context_binding.mode` records the request,
`effective_mode` requires a Deck receipt. A missing effective mode is
unconfirmed. Reuse the same request ID and input after a lost response.
The existing `compile-context` modes preview, pointer, full and delta
remain separate from execution modes.

## PromptSubmitted v1 (local adapter preview)

Run `wumode prompt-submit capabilities` offline. Unbound sources report `copy_only`.
On Windows the desktop source also advertises opt-in `thread_panel_v1`.
The diagnostic `inspect` consumes one native event on stdin (maximum 2 MiB).
It never publishes, opens transcripts, supplies model context or installs a hook.

```powershell
'{"hook_event_name":"UserPromptSubmit","session_id":"00112233-4455-4677-8899-aabbccddeeff","turn_id":"11112233-4455-4677-8899-aabbccddeeff","prompt":"synthetic"}' | wumode prompt-submit inspect
```

Expected result includes `valid_candidate=true`, `published=false` and
`reason=target_unverified`. Never install this diagnostic as a hook.
[Codex hooks](https://developers.openai.com/codex/hooks/) provide a session,
turn and prompt before model processing. Other hooks may still reject a turn.
Activity keeps its original heartbeat semantics.

The executable host examples are `TestLocalOnly` and `TestDesktopJoin` in
`internal/submission`. They use synthetic trusted host bindings. The Windows
diagnostic below cannot create one. A production host must prove the native
source, manual origin, active thread and unique window activation. A title,
PID, foreground window or field from hook JSON cannot establish this.
Never take a target from the Hub or forward the event to activity.

For desktop, require a live project-scoped async hook and an independent
native item. The Windows host uses [App Server](https://developers.openai.com/codex/app-server/)
over private local stdio. It verifies the root thread and working directory
before binding. A hook for the bound session authorizes a bounded lookup
of that turn only via `thread/items/list`. Compare a unique fresh user item
with a client ID, native ID, timestamp and exactly one text part to the
transient salted digest of the submitted text. No background history scan.
History never starts a submission. An absent, delayed or ambiguous item
fails closed. `Candidate.Corroborate` is the alternative for an owning host
with direct `item/started` notifications. Neither check replaces the later
Waza body match in Deck.

A steer may share a turn. Desktop submission_id is a UUIDv8 from the first
16 bytes of SHA-256 over `codex/item/v1`, thread, turn and native item ID
separated by single zero bytes (UTF-8, no trailing separator), with version
and variant set. CLI preview retains the turn ID. No prompt or clientId is
used for identity. The following fixture illustrates the metadata envelope.

```json
{"version":1,"kind":"PromptSubmitted","source":"codex-desktop","session_ref":"00112233-4455-4677-8899-aabbccddeeff","submission_id":"de5603d8-7a3d-8dae-bb90-c727a43a545b","submitted_at":"2026-01-01T10:00:00Z","target_ref":"window-generation","matching":"local_text"}
```

The consumer borrows `Local.TextIfCurrent(live, now)` for local matching.
JSON omits text. Use an immutable window activation with a start and expiry.
Issue a new reference on every navigation, focus change, reauthorization,
window recreation or lease renewal, including return to the same conversation.
Recheck authorization and `Local.Current` before display. Keep the original
UTC timestamp. Deduplicate by source, session and submission ID. Drop stale
events (two seconds), inactive bindings, cancellations before submit, child
events, missing IDs or missing text. No queue for later playback. A disabled
or busy receiver must never delay input. The adapter stays off until explicitly activated.

### Isolated Windows diagnostic

Build `go build -trimpath -o check.exe ./internal/submission/cmd/desktopcheck`
in an isolated lab. Start `check.exe listen <fresh-uuid>`. Use a project-only
`UserPromptSubmit` command calling the same absolute executable with
`sample <same-uuid>`, async enabled and timeout 3 seconds. Have the user
review the project and hook separately. Never bypass trust. Neither command
installs configuration. Retire the lab hook after the experiment.

Only synthetic WAZA43-A, WAZA43-B or the two lines together qualify, with
one optional terminal LF or CRLF in the diagnostic only. When
offline the sampler exits without parsing. The local-only named pipe carries
fixture number, native UUIDs and diagnostics in memory. Receiver output
includes ordinal session numbers, repeated-turn flags and process correlation,
never input, paths or native IDs. Exit after 12 connections or 15 minutes.
In a negative control a synthetic command run by a tool in a foreground
desktop session satisfied both ancestry and foreground checks. These are
diagnostics only. Never use them to authorize delivery.

For a real window test start `check.exe panel <uuid>` in the trusted
test directory. Send a single JSON object with `session` (root thread UUID)
and `runtime` (absolute packaged Codex runtime path) to stdin. Have the
calling host open the one-use loopback URL **in that exact thread**. Never
publish, log, reuse or accept an externally supplied panel URL. A user must
click Bind inside this tab. The URL is a capability, not a way to discover
or select a thread. Do not copy it into other windows or threads.

### Opt-in Windows Deck bridge

One local session, at most 15 minutes. No global installation. The parent
WuMode.exe starts the same CLI image used by a reviewed project hook.
Use a fresh UUID for the local pipe. Supply the same startup object as the
diagnostic and keep the private stdin pipe open for the entire session.

- Parent invokes `wumode prompt-submit host <uuid>` with inherited stdin
  and stdout pipes. A terminal or file redirection is not a supported sink.
- Async hook invokes `wumode prompt-submit hook <uuid>` on native input.
  It writes nothing on stdout. If the receiver is absent or busy, drop.
- Parent consumes UTF-8 JSON lines in memory, never logs these lines.
  `type=panel` supplies `url` for the scoped tab. `type=lease` supplies
  `hwnd`, `target_ref` and `at_ms`. Empty reference, stale receipt (240 ms),
  loss of foreground or child exit invalidates the target. A lease is not a
  submission. `type=submit` supplies the v1 `event`, native `hwnd` and
  short-lived private matcher input `text`. Never forward this frame.
  Require a matching live lease, recheck native foreground and authorization
  at playback and cancel on invalidation. Close stdin on stop or revocation.

The host binds a single-use tab through a trusted click, foreground Codex
window, geometry, process lifetime and frame sequence. A hidden tab, gap,
navigation or lost foreground requires a fresh click. While the verified
Deck parent has focus, suppress all deliveries. Return to the same window
with an uninterrupted tab requires a new frame and rotates the activation.
The cooperative desktop and local parent are trusted. Image paths and window
ownership alone do not authenticate a submission. This is not a defense
against a compromised local user or desktop. The tab must stay attached to
the selected conversation. Default unattended operation stays disabled.

### Observed desktop evidence

Windows Codex 26.1218.14179.0 with runtime 0.180.0-alpha.5.1. The test
confirmed real project hooks, two sessions, two distinct same-turn user
items and zero extra receipts for Shift+Enter followed by clearing. Switching
threads hid the panel and stopped rendering. A different session was
rejected. With the new session explicitly bound, a real user message reached
the in-process test consumer in 215 ms after hook receipt (464 ms from the
native item). Redelivery of that exact event was rejected. Leaving the
window revoked the activation. These numbers exclude Deck and rendering.
Existing threads may not pick up a newly reviewed hook. Missing callbacks
must stay silent. No hook or tab is installed automatically.

### Standalone source inventory

`wumode prompt-submit sources` reads the embedded hook catalog and includes
native session resolvers outside that catalog. Versions are observations on
the test machine. They do not describe the current user's installed software.
The standalone command has no live lease and always reports copy_only.
`integration` records the existing identity or session-start integration.
Only a verified local host may activate the Windows Codex submission route.

| Source | Observed version | Native evidence and disposition |
| --- | --- | --- |
| Codex desktop | 26.1218.14179.0 | UserPromptSubmit, native item, visible thread and window. Verified with runtime 0.180.0-alpha.5.1 and Deck WI-276. |
| Codex terminal | 0.175.0 | Session and turn candidate. Terminal window mapping unverified. |
| Cursor | 3.36.4 | [beforeSubmitPrompt](https://cursor.com/docs/agent/hooks) may be vetoed. Conversation and generation identify a candidate only. |
| CodeBuddy CLI | 2.191.9 | [UserPromptSubmit](https://www.codebuddy.ai/docs/cli/hooks) can block. Require session and generation for diagnostics. No verified target. |
| DeepSeek Harness CLI and desktop | 0.4.0-rc.1 and 0.4.0.0 | [agent/created](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/core/agent/README.md) provides agent identity. Queuing, steering and injecting context are different actions. No verified user submit or window. |
| Antigravity CLI | 1.6.4 | ANTIGRAVITY_CONVERSATION_ID identifies a conversation. Submit and target unverified. |
| Claude, Copilot, Gemini, Windsurf, OpenCode | unverified | Catalog only. No validated version, signal, identity or target for playback. |

Use `wumode prompt-submit inspect SOURCE` for offline fixtures only, never
as hook output. Cursor and CodeBuddy accept one native JSON object. DSH
accepts a projection with event agent/created and agent.id, classified as
not_user_submit. The old inspect form still selects Codex. The probes reject
oversize or malformed events. They never echo prompt or identity, write
configuration, or publish. Missing text, cancellation, repeated or multiline
input, different sessions and forged targets are covered by contract tests.
No live submission verification is claimed for the additional harnesses.

After the focus sampling fix, the reviewed Codex tab lost its lease on
Alt+W, acquired a fresh lease on Escape and revoked it on navigation.
This test had no submission hook installed. Recheck Enter separately.
