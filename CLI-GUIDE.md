# WuMode Client command guide

[Overview](README.md) · [简体中文概览](README.zh-CN.md)

Connect a coding agent to [WuMode Hub](https://github.com/zxy920319/WuMode-Hub) from a project checkout. Read a handoff, check requirement changes and report progress without copying credentials into the repository.

[Build and test](#build-and-test) · [Install](#install) · [Ticket handoff](#read-a-ticket-handoff) · [Memory](#memory-commands) · [Diagnostics](#read-only-diagnostics-by-project)

## History, Hub owner actions and local Deck

Start with `wumode help history`, `wumode guide owner` or `wumode guide local-deck`. Use matching current Hub and Deck builds. Keep approval prompts, private handles and credentials out of chat.

## Connect an authorized checkout

With `wumode` on PATH, open the target repository and inspect the projects available to this device.

```powershell
wumode projects --access
wumode init --list
wumode init
```

If several projects match, use `wumode init --project-id <UUID>` to select one. Check the returned project and follow the JSON `next` field. Initialization writes the local binding to `.wumode/config.json` and reuses existing authorization. Hub checks permissions on each operation.

## Repository scope

This repository ships the Go executable, official Skills and a copy of the client protocol types. You can build and test it independently of the Hub checkout.

## Build and test

```bash
go test ./...
go build -trimpath -o wumode.exe ./cmd/wumode
```

To compare skill and response sizes with fixed offline examples, see the [token baseline](docs/token-baseline.md).

`go test ./cmd/wumode` skips the Docker Hub fixture unless `WUMODE_TEST_REMOTE=1` and `WUMODE_TEST_HUB_ROOT` points at a Hub checkout that contains `cmd/core`. Pass `WUMODE_TEST_CLIENT_EXE` to run a specific client binary.

## Secrets

Do not commit device credentials, grants, tokens, personal hostnames, or local profile directories. `.dpapi` files stay in the user config directory.

## Install

Do not replace an existing PATH client unless you intend to switch the installed binary. Build into a separate directory first, then run `wumode.exe doctor`.

## Memory commands

With the selected device and project prefix run `memory status` first.
Use `memory work` for JSON commands on stdin, as described in the
[bundled guide](cmd/wumode/skills/wumode-memory/guide.md).
Use `memory local-charter` after Hub activates local Git. A Hub without
this capability still supports `memory charter` with an independently
verified commit. Do not silently skip verification.

The owner can use `wumode memory owner https://your-hub` without a project.
Send one envelope such as `{"Command":{"Action":"list","Query":"design"}}`
via stdin. The command uses an ephemeral owner session on the configured
HTTPS origin. Password-based installations accept Password in the envelope
from protected stdin only. Never put it in command arguments or shell history.
For a project action set EnableProjectMemory to true in the envelope and
Project to its UUID inside Command. This opts in for that session only.

Save requires ID, RequestID (different UUIDs), Revision (0 to add), Title,
Body and Category (preference, habit, goal, note). Use history with ID, then
save with the latest revision to restore an earlier entry. For diff and
export supply Entries with ID and Revision. For preview supply Filename
and base64 Data. Repeat those fields on import with Preview, Selected
(zero-based) and RequestID. Use organize then apply for duplicate cleanup.
Use Confirm only for reviewed replacements or irreversible forget.
Read activity and pending before deciding on candidates. A lost response
can be reconciled via receipt with Receipt equal to the original RequestID.

## Business operations

Run `wumode capabilities` with your existing device and project selection.
For an entry such as `manage business workspace.records`, keep that selection
and run `wumode business workspace.records`. Read the result in `context`.
Pass filters as a single JSON object on stdin, for example in PowerShell

```powershell
'{"input":{"From":"2026-12-01","Days":7}}' | wumode business calendar.personal.agenda
```

Writes also require an outer `request_id` UUID. Keep it with the original input.
The Hub uses existing workspace access for daily operations, including binding
an accessible GitHub repository. Verify the resulting object. For an interrupted
write, follow the [recovery steps](PROTOCOL.md#direct-writes-and-recovery).

## Interactive automation

Use `wumode capabilities` for current access and `wumode automation discover` for
active project revisions. An empty discovery result can mean there is no active
mapping. With business access, no extra manager or per-revision approval is
needed. Unattended Assistant delegation remains independent.

Use the same project and device flags as for other commands. Pipe one JSON object
to `automation <action>` or `automation admin <kind>`. The CLI wraps the existing
`manage` automation request, preserving the top-level `request_id`. The response
is in `context`. For example, `automation admin impact` takes a prompt or combo
`id`, and `automation admin runs` takes `ticket_id` and an optional `offset`.

Use `admin catalog`, `admin get`, `admin draft`, `admin preview`, `admin publish`,
then preview the revision before `admin select`. Supply the current version and
preview where required. For `automation invoke` supply `definition_id`,
`ticket_id` and a fresh UUID as `request_id`. If interrupted, use
`automation reconcile` with that original request ID before retrying.
`automation admin run` wraps a nested `request` for monitoring or control.
Only the assigned session can submit the current step. Owner confirmation
and external delivery policy still apply. The generic `manage` form remains
available for existing integrations.

### Move the associated local product profiles

Use the same explicit device and project prefix as above. Save the original Hub identity with `hub remember` before the outage. Preview first, review the project, device, CLI build and product results, then confirm once.

```text
wumode --project <UUID> hub products https://old.example https://new.example
wumode --project <UUID> hub products https://old.example https://new.example --confirm
wumode --project <UUID> hub products https://old.example https://new.example memory --confirm
wumode --project <UUID> memory status
```

Read every entry under `products` even on exit 0. The CLI profile is saved first. Memory uses this project. Vault uses this device across projects. Both require their own credential checks against the verified target. No job, pairing or delivery is dispatched. Profiles belonging to a different device stay unchanged.

- `verified_preview`, `applied` and `unchanged` refer to the profile. For retries use the original order of addresses and specify `memory` or `vault`. Resolve a lock or changed file before retrying.
- `not_configured` only describes this slot. `unauthorized` requires an owner check. For `verification_unavailable`, check TLS, Hub version and connectivity. Leave other bindings and incompatible paths untouched.
- For a paired Deck use **Connections → Change Hub address**, even if the previous server is offline. Deck calls the same preview, asks once, updates its own receiver, then checks the project and reports each result. For a network error, restore connectivity and retry only the failed connection. For a denied request, check access to the selected project. Verify an inactive credential in Hub before considering a new pairing. Running the CLI alone leaves Deck at `refresh_required`. In Deck run the connection check on the same project to refresh the registration. Verify with `projects --access-read-only` and explicit `status` after refresh and restart.
- `deck_inventory` reports the current Windows user's MSI registration and the matching host in this session. `registered_version` comes from matching manifest and worker entries. A running process is no proof of connectivity. `not_installed` means no per-user MSI registration, with portable copies untracked. Incomplete metadata or denied process queries stay explicit. This check never launches a registered path or returns local paths. Memory and Vault use the reported client version and their own product grants.
- To return to the original address, stop writes and reconcile both sides first. Reverse the addresses and preview again. The original must still pass identity and authorization checks.

## Read-only diagnostics by project

Run `wumode doctor --json` in your agent session. Inspect `projects` for current, verified routes and granted scopes, then follow the matching `checks[].next_action`. Use `wumode --project <UUID> doctor --json` to check a single binding, keeping the original device prefix when required. For Cursor retain `--session cursor:<current-session>` before project flags. The PowerShell commands refer to the original full session value as WUMODE_SESSION_ID so shared output contains no conversation ID. Check that value before use or keep your original prefix.

No route is chosen on ambiguity. A denied or expired grant requires checking the device in Hub Access. Offline and incompatible protocol results have separate remedies. No host event receipt means hook health is unknown. A working manual query remains usable. This mode does not pick up credentials, launch an agent, run init or change the default project.

## Check requirement changes

Run `wumode --project <UUID> requirements <ticket-UUID>` after creating a ticket or revising a decision. Keep the original device and session flags. Check `effective`, `history`, `review`, `candidates` and `blockers` before proposing any change. The command only reads. Partial overlap and a similar title leave the original requirement in effect. Use the Hub requirement history contract for explicitly authorized decisions.

## Move a Windows CLI binding

Keep the exact project and, if required, its original `--device <UUID>` prefix.
Replace both HTTPS origins with canonical addresses without a trailing slash.
The selected profile may be shared by multiple conversations on that device.

```text
wumode --project <UUID> hub location
wumode --project <UUID> hub remember https://old.example
wumode --project <UUID> hub relocate https://old.example https://new.example
wumode --project <UUID> hub relocate https://old.example https://new.example --confirm
wumode --project <UUID> status
wumode projects --access-read-only
```

Run remember while the original Hub is trusted and reachable. It stores the
verified instance key and binding in the encrypted profile. If the original is
already offline and no key was saved, verify the new installation with the owner
and pair again. Never copy a token or take a key from the candidate itself.

The preview and confirmation each check TLS and a fresh signed challenge before
sending the original grant for live validation. Trust roots stay unchanged.
Exit 0 reports local, remembered, verified_preview, applied or unchanged in JSON.
On error the CLI exits 1. Check location after any interruption, preview again
after a conflict and resolve certificate or authorization errors before retry.
An unchanged result means the binding already points to the verified target.
With `hub relocate`, only the selected CLI profile moves. Check other projects, Deck, Memory and
Vault separately. Execution records and pending writes stay in place. Check the
original ticket context and history before syncing unresolved requests. Keep
the original request IDs.

### Find candidate addresses

With the original device and project prefix, `hub discovery on` enables
notifications on explicit status checks. Use `hub discovery off` to disable
them again. The default is off. No background loop runs. `hub discover`
requests a single notice on demand from the trusted origin. The list is
informational and never contacted automatically. If that service is offline,
use `hub discover https://stable.example https://new.example` for anonymous
identity probes at up to five explicitly supplied addresses. Each result
distinguishes verified identity, unavailable transport and unverified identity.
No addresses are saved by discovery. Choose one and use the manual relocation
flow to verify the current grant and confirm.

## Current interfaces

- Source baseline: Hub `9c8e3e49552c03516951942dc24854ec65a93a10`.
- Binary name is `wumode`.
- Existing Windows device credentials remain valid. The client uses only the WuMode profile directory.
- Session identity is `--session`, then `WUMODE_SESSION_ID`, then `CODEX_THREAD_ID`, then `ANTIGRAVITY_CONVERSATION_ID`, then `CODEBUDDY_SESSION_ID`. When none is set, `DSH_SESSION_ID` is the final identity source for shared-device agent commands and maps to a deterministic UUID session. `wumode dsh` remains the explicit per-project path using its `dsh:` native.
- The CLI sends `WuMode-Version`.
- `memory charter` reads `reference:wumode-collaboration` in Space `wumode`.
- `doctor` and `doctor --json` return the same read-only report. Use `doctor --for codex.login` for a local login check.
- From a checkout, `wumode project` resolves `.wumode/project.yaml` to a Hub project. If the YAML file is missing, `wumode` falls back to matching the Git `origin` remote against authorized Hub repositories. A slug is accepted only after Hub access and repository checks. Commands without `--project` use that binding and prefer the matching unified device. An existing local execution keeps its original device. A denial does not switch identity.
- `wumode capabilities` checks the current checkout without updating its configuration. To select a known target, use `wumode --device DEVICE_UUID --project PROJECT_UUID capabilities` (omit `--device` for a default route). Read `context.operations` for the actual entry, target and status of each operation. A project grant alone does not guarantee an entry or the required business rights. See the [query contract](PROTOCOL.md#capability-discovery).
- `wumode init` is the first hop for a new coding Agent in a checkout. It reuses the current agent's existing device/project authorization, verifies the scopes needed to open and finish tickets, and atomically writes `.wumode/config.json` (`schema_version`, `hub_url`, `project_id`, optional local `slug`). It never stores tokens in the repository. A successful run prints one short JSON object whose `next` is `wumode next`; a failure exits 1, prints structured stdout, and writes a `Next step:` to stderr. An existing binding to a different project requires `--relink`, and relinking fails closed while old work is active. See [docs/agent-onboarding.md](docs/agent-onboarding.md).
- `wumode hook list` exposes the single harness catalog and `wumode hook session-start --harness <id>` is the normalized session-start entry. The Cursor adapter reads its native stdin envelope and emits one short `additional_context`; the DSH plugin in `integrations/dsh/wumode-session` calls the explicit DSH form after `agent/created`. Hooks only discover and point — they do not call `next`, create/prepare tickets or load skills. See [docs/session-hooks.md](docs/session-hooks.md).
- `wumode next` reads the current bound project's task summary and returns a compact, ordered list of work that is not done/cancelled, without suggesting a start or a new ticket. Check the user goal and ticket context before picking work. `wumode start --new "<title>"` creates a draft ticket when no existing ticket fits, returns its key and `next`, and does not claim it. Project lookup still happens only among locally authorized projects; init does not create a project, call `connect`, or change Hub repository settings.
- `wumode execution` lists local execution state keyed by `execution_id`.
- `wumode start WI-123` matches that ticket key exactly, claims and starts it, and resumes the same session's execution on repeat. A new ticket is a draft: read it with the bundled `ticket-rubric` skill, then supply its description and acceptance criteria to `wumode prepare WI-123` as JSON on stdin before running `start`. `prepare` never invents requirements; ask the owner when a real product decision is missing. `take` continues another session's run after `--from` and `--confirm`. `note` records progress. `done --check` lists missing acceptance, goal, and merge proof. `done` completes only with supplied evidence.
- After an execution has been claimed and started online, `note` and `done` can queue locally if Hub is unreachable. `start`, `claim`, and `take` stay online-only. `wumode sync` sends the original request ids. `complete` needs `sync --confirm`. Conflicts keep the local record. Sync is manual.

Copied protocol packages:

- `internal/remote`
- `internal/desktop`
- `internal/core/repository`
- `internal/core/executioncontext`
- `internal/core/canonical`
- `internal/core/contextpack` (pure compiler, controls and preview fixtures)

When Hub changes the remote or Desktop wire format, update these copies from Hub and run the matching protocol tests.

## Start with a small read

Run `wumode --help`, `--version`, `help COMMAND` or `commands --json` offline.
`describe OPERATION` returns the local contract when available. Add `--schema`
for a JSON Schema of the documented input. Reuse it for that operation while
its `schema_id` matches. For example, try `describe ticket.create --schema`
or `describe compile-context`. Generate your own fresh IDs for a new write.
The create example covers the minimal form. A usage-only or unverified result
does not supply a schema. Always check live authorization separately.

```powershell
wumode --project $project capabilities --for 'board.overview,board.history,board.context'
wumode --project $project brief
wumode --project $project brief --ticket OLD-17
'{"ticket_key":"OLD-17"}' | wumode --format compact --project $project compile-context
```

Keep the selected device and project. The filter uses the complete live
catalog internally. Use exact Hub operation IDs such as `board.task`.
Inspect `unknown` and `non_cli` alongside the
operations. A conditional entry still requires target and version checks.
Brief calls read the current Hub state. Treat reported progress as a lead.
Open context for ownership, active blockers and complete requirements.

The global `--format` goes first. Omit it or use `json` for the original
contract. The other views support status, overview, next, capabilities,
context and compile-context. Use `human` for indented successful responses
or `debug` for command, output size and exit code only. Project overview returns project identity and rules. Read specific delivery records only when required. Compact limits next to five candidates and
otherwise preserves standard read fields outside the handoff projection.
Use capabilities filtering or brief for narrower reads.

### Project guidance on demand

For execution use `wumode work [--project SLUG] NUMBER...`. Both work and
brief accept an explicit prefix, e.g. `wumode --project UUID work NUMBER...`.
Keep any explicit device before the project. Rerun a cancelled read. For
uncertain writes reconcile the original request first (`guide recovery`).
Only with authority to schedule and after reviewing holds, use a returned
`ticket schedule KEY --if-current STAMP` to move a prepared backlog leaf
to todo. This checks the current version and verifies the write. Follow
the returned work command to review the new state before starting.

The read-only work check shows stopped tickets separately and shares applicable
requirements across the others. Read the text for holds, owners and exceptions.
Only when allowed, run that ticket’s returned `start … --review …` command
from its own working directory. It verifies the checkout, claims when
needed, starts and reads back. Resolve `checkout_before_start` first.
Look up a specific branch with `git branch --list BRANCH --format='%(worktreepath)'`.
Keep test logs local. Capture each command's exit before running the next,
check diagnostics even on zero, and report counts, failures and log paths.
A stale review requires a fresh read.
The client uses ordinary Markdown headings and the current ticket to defer
unrelated sections. No document registration or topic labels are needed.
Identical standalone paragraphs in different rules can share a numbered
`【同文N】` marker. Read the marked text in each original scope, including
its local exceptions. Use `--full` for the unshared wording.
Ticket requirements, ancestor exceptions, state and evidence
stay visible. If the task expands, a condition is ambiguous or a procedure
is missing, read `wumode work --full 676 677` (or `work --project hub --full
676 677`) before acting. This shows every verified rule for eligible tickets.
It does not lift a hold, expand access or acknowledge a change.

An acknowledged snapshot can still differ from the charter at execution
start. On an owned run, `review/charter` shows this difference requires
review and withholds the start command. Compare the current charter with
the acceptance criteria and record its impact. Preserve explicit human
checks. Pause conflicting actions. A pending snapshot still blocks work.

If the entire previous focused response is still visible in the same
conversation, pass `work --present RULES_ID 676 677` using `review.rules_id`.
One handle covers the batch in order. Never combine it with `--full`. Omit
it on a fresh start, after compaction or after truncation. The client rereads
all sources and access. On an exact match it can also reuse the earlier
scope, description and parent requirements. Current ticket acceptance,
exclusions and live facts remain visible. An identical parent exclusion
can refer to the current ticket. Changed ownership, execution, requirements
or source version restores the relevant text. Nothing
is cached as authority. See [the read-only benchmark](docs/token-baseline.md#work-reads).

Use `files get WI-007 shot.png --out review.png` to fetch an exact attachment
from a ticket into a new local file under the current directory. Duplicate
names require explicit file and version selection via the JSON interface.
Only the path, size and digest return. Open the file only if needed.

Use `note` for progress and `done KEY --check` for missing evidence.
For a merged code ticket, `done KEY --check --pr 42` reads the bound GitHub PR
through authenticated `gh` and fills the head and result commits. Use the same
`--pr` on submission. Supply both verified hashes explicitly if gh is unavailable.
The Hub enforces merge and delivery gates. Provide actual acceptance evidence.
A queued or unverified write requires reconciliation before repeating it.
A done state alone says nothing about tests, PRs, parent closure or deployment.

Keep plain `brief` for identification. For current objectives and exceptions
use `brief --intent overview` or `brief --ticket KEY --intent implement`.
Implementation briefs include the full sanitized description, scope, exclusions and acceptance criteria. Check scheduling restrictions before claiming. A ready backlog ticket cannot be started directly.
Check `unconfirmed` before using a summary. Run `guide brief` for other intents.
Verify published sources directly when structured guidance is unavailable.

- `next --suggest` compares a bounded set without claiming work. Use `guide suggestions` for limitations.
- `guide onboarding` covers the optional local preview and repository suggestions.
- `guide decisions` selects a method for design tradeoffs, priorities or research.
- `guide corrections` explains scoped reviews and feedback. The comparison requires the matching Hub capability.
- `guide milestone-child` describes normal child closure where available.

See [M5 validation and rollout limits](docs/foundations-validation.md) for paired costs and tested versions.

Compact preview and delta rows carry authority, state, source references,
text and an optional block ID (defaults to the first locator). All indexes
start at zero. Resolve each reference against `sources`, replacing `{id}`
in the locator with the object ID unless the reference ends in `literal`.
Check `shortened` for abbreviated row indexes, and check original omissions,
missing evidence, restrictions and conflicts even after a successful read.
Repeat the same input with `--format json` to expand. Compare the basis
before relying on the result. A new basis requires a fresh review.
Pointer exposes only the lookup and its constraints. Full stays unchanged.

Only save a full view you actually read. Delta revalidates the live identity,
permissions, execution ownership and selection before comparing fingerprints.
Older baselines without execution and topic bindings require a new full read
and explicit save. Never set `context_present` after losing the original text.

## Read one skill topic

Run `wumode guide` offline to list topics. Use `wumode guide access`
for a route problem or `wumode guide handoff` when resuming work. These
topics ship in the executable even when only one skill is installed.

`skill status` reports the number checked and lists exceptions by path and
status. `skill status --full` includes all files and LF-normalized SHA-256 digests.
`skill diff` and `skill sync --check` show only differences. All three are
read-only. `skill verify` exits nonzero on any difference. Append a skill
name to narrow the check. A full `skill sync` installs the ten entries,
including the new project, calendar and automation skills. It retires the
recognized wumode-desktop entry after installing wumode-deck.
Review custom, unsafe, incompatible or damaged paths before upgrading.
Only known official revisions can be replaced. Their backups stay beside
the new files. Rerun sync after interruption, then verify the inventory.

## Daily commands

Keep the same device, project and session prefix. The following commands
read JSON from stdin except for calendar and inbox. Use fresh UUIDs for
new objects and write requests. Preserve those IDs for reconciliation.

| Command | Input and readback |
| --- | --- |
| `project create` | Send object_id, request_id, title, source (project key) and optional summary. Inspect project_access and project_verified separately. An unverified pickup does not mean creation failed. |
| `ticket create` | Send object_id, request_id, title and optional description, priority, tags, goal, state or parent. This short form uses flat fields. The existing `describe ticket.create` documents the nested manage form. |
| `ticket edit` | Send object_id, request_id, row_version and changed fields. Recheck context on conflict. |
| `ticket move` | Send object_id, request_id, row_version and parent (UUID or null for root). Reopening an ancestor needs separate confirmation. |
| `pr link` | Use the workspace.link_pull business envelope from `guide delivery`. A verified association includes the repository, target and head. |
| `calendar agenda YYYY-MM-DD [DAYS]` | Reads 1–42 days. With `--format compact` read 15 rows at a time and append `--page N` to continue. Apply common values to each row. Check basis for changes. Use full JSON for edits. |
| `inbox pending` | Read pending decisions without responding. |
| `waza` or `combo` followed by `list`, `get` or `save` | See `guide prompts` for JSON. Save checks the new version and exact body or ordered step IDs. |
| `assistant dispatch`, `assistant history` | See `guide deck` for business envelopes. Match the request, device, agent, snapshot and requested context mode. Check history for the actual result. |

Daily operations return structured failures. For JSON reads and writes
such as `context`, `manage`, `business` or `memory work`, put
`--errors json` before the route to get code, operation, retryable and next.
On uncertain delivery read back the object before resending. Use the same
session, request_id and payload. The CLI never approves an ancestor reopen
or a merge on your behalf.

## Read a ticket handoff

For ready tasks request current requirements directly. This read does not claim or start work.

    '{"purpose":"work","ticket_keys":["DEMO-17","DEMO-18"]}' | wumode compile-context

Use 1–16 distinct keys in one project. For each ticket, read its text and the entries
indexed by its one-based uses list in shared. A failed or incomplete read returns
no batch. Split an over-budget batch or increase its budget. The compiler checks
pinned publications, the charter, current evidence and explicit references. It
keeps unstructured requirements whole and skips speculative tag searches and
the handoff questionnaire. This view cannot serve as a baseline receipt.
For a single full package with citations or a previously acknowledged delta, use
ticket_key and purpose work with the same baseline procedure below.

Run `wumode compile-context --help` without signing in. For a live read, set
`$project` to an authorized project UUID and replace OLD-17 with the ticket key.
If the route requires a device, keep `--device $device` before `--project`.

Start with the ticket key for a compact preview. Check the latest report,
the order of steps to clear a blocker and the available completion records.

```powershell
$preview = '{"ticket_key":"OLD-17"}' | wumode --project $project compile-context | ConvertFrom-Json
$preview.payload
$preview.missing
```

Exit 7 means the preview has gaps. A title shown in place of an empty Goal
is a clue. Check the current requirements before acting. For completed work,
look up the original evidence for each repository and the reason a parent
ticket was closed. Reports, historical receipts and merges cannot confirm
that a change is running in production.

Request `full` explicitly for the seven questions and complete requirements.
It defaults to 64000 Unicode code points. A smaller explicit budget still
applies. Missing required acceptance criteria on a parent block full output.

```powershell
$view = '{"ticket_key":"OLD-17","mode":"full","purpose":"handoff"}' | wumode --project $project compile-context | ConvertFrom-Json
if ($LASTEXITCODE -eq 0) {
    $view.payload
    foreach ($index in $view.citations.'handoff/5') {
        $view.sources[$index]
    }
} else {
    $view
}
```

The full handoff covers the goal, motivation, decisions, rejected options and
reasons, verified results, open work and next step. The example also shows the
sources for question 5. Check the cited records, including failures. Leave
unknowns open where evidence is missing.

When Memory is available, omitting `include_shared` permits checking the
project's required charter. Ordinary searches remain project-scoped.
Use `"include_shared":false` to exclude shared material, or `"memory":"off"`
to skip Memory entirely. These choices can leave a required source
unavailable. If `full` fails, inspect the gaps with an explicit preview.

```powershell
$preview = '{"ticket_key":"OLD-17","mode":"preview"}' | wumode --project $project compile-context | ConvertFrom-Json
$preview.missing
$preview.conflicts
$preview.omitted
```

Refresh `context` after source changes. For original records, read
`evidence` using the resolved ticket UUID and the same project access.
Reading never sends `ack` or authorizes execution. Keep the package private.
Use `"mode":"pointer"` for a minimal reference and `"format":"json"` for
structured blocks. See the [read contract](PROTOCOL.md#context-preview)
and [recall guide](docs/context-recall.md).

## Check what changed in the same session

Use this only while the original handoff is still in context. New sessions
should read the full handoff under their own permissions. The examples below
use a synthetic ticket that requires no Memory sources. Keep the same project
and device flags throughout the online reads.

After upgrading, if Memory is enabled and you omit `include_shared`, the
automatic charter scope needs a new baseline. Review the current full result
and save only after explicit confirmation. Explicit true, explicit false and
`"memory":"off"` retain their previous bindings.

First, read the full result. This step saves nothing.

```powershell
$request = @{ticket_key="OLD-17"; mode="full"; memory="off"}
$view = $request | ConvertTo-Json -Compress | wumode --project $project compile-context | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { throw "Full handoff unavailable" }
$view.payload
```

Only after the user explicitly marks this result as viewed, save its local
baseline. The client checks that the content ID still matches a fresh read.
If the source changed, read and review the new result before saving.

```powershell
$save = $request + @{viewed_content_id=$view.content_id}
$saved = $save | ConvertTo-Json -Compress | wumode --project $project context-baseline save | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { throw "Baseline was not saved" }
$saved.baseline_id
```

To check for changes later in that session, keep the same authorized
sources and purpose. Set `context_present` only if the original result
is still available to the reader.

```powershell
$delta = @{ticket_key="OLD-17"; mode="delta"; memory="off"; baseline_id=$saved.baseline_id; context_present=$true}
$changes = $delta | ConvertTo-Json -Compress | wumode --project $project compile-context | ConvertFrom-Json
if ($LASTEXITCODE -eq 0) { $changes.payload } else { $changes }
```

Check changed criteria and evidence against the cited sources. An unmatched
item or changed selection can return `partial` (exit 7). An omission alone
cannot prove withdrawal. The comparison never advances the baseline. For
`baseline_required` during comparison, start with a fresh full read. If
save returns this error, check that Windows allows the CLI to create its
protected store in the user profile. Continue with full reads if storage
is unavailable. On access denial, stop.
Windows protects the manifest with DPAPI. The [baseline protocol](PROTOCOL.md#local-context-baselines)
lists scope and retention limits.

To remove this baseline locally, even offline, run the following command.

```powershell
@{baseline_id=$saved.baseline_id} | ConvertTo-Json -Compress | wumode context-baseline forget
```

## License

First-party work in this version is available under the [MIT + No Capture License 1.1](LICENSE) (`LicenseRef-MITNC-1.1`), a source-available license. Third-party materials retain their own licenses. For earlier versions, see the license shipped with that version.

### Device-aware discovery

`projects --catalog` is a read-only local integration. It returns verified routes and separate failed probes by origin, slot and known device/workspace. A missing route or HTTP 401 alone cannot establish revocation. Keep diagnostic exports aggregated using `projects --diagnostics`.

### Resume device connection

Run the same connect command after interruption. The current Windows user retains
the protected request until acknowledgement or Ctrl+C. The same receipt can be
confirmed again after a lost response. An empty workspace needs an active project.
Deck retains the request across restarts and discards the acknowledgement journal
after recording the result. A revoked device stops pickup.
