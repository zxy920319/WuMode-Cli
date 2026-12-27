---
name: wumode
description: Choose a WuMode project, check access, find the relevant skill or recover a connection. 用于项目选择、授权和恢复。
---
# WuMode

Choose the project from the user's intended outcome and checkout. Keep credentials private.
## Device and project

Run `wumode init` once for a new checkout or Agent. It resolves an authorized
Hub project, checks the scopes needed to start and finish tickets, and writes the
local `.wumode/config.json` identity without storing credentials. Follow the
JSON `next` on success, usually `wumode next`, to see current work; read
`overview` and published instructions before project work. On a non-zero exit,
follow the `Next step:` on stderr. List authorized candidates with
`wumode init --list`, then use `wumode init --project-id <uuid>` to pick one and
`--relink` only to deliberately replace an existing binding. Init never creates
a project, pairs a device, or grants access.

When opening a new ticket, `wumode start --new "<title>"` creates a draft and
returns its key. Read the bundled `ticket-rubric` skill, then send the
reviewed description, scope, and criteria to `wumode prepare <key>` as JSON on
stdin. Run `wumode start <key>` only after prepare reports `ready: true`. Ask
the owner about real product choices instead of inventing requirements.

Run `wumode projects --access` first. Match origin, workspace_id and project_id.
Use `wumode --device <device_id> --project <project_id>` if use_device_flag is
true, otherwise `wumode --project <project_id>`. Keep this prefix for every
command. For a live execution keep its original device. Reuse an approved
device across chats and restarts, with the current chat's own session ID.

Check `status` and `capabilities` on that target. Verify device_id, workspace_id,
project_id and the operation in context.operations. Only a live business_access
decision covers future projects. A legacy unified_device or all project scopes
alone cannot establish that decision. Respect missing routes, owner decisions
and business prerequisites. Do not retry refusals under another identity.

### Explain access in the user's language

Use the same verified registration, Hub and workspace for both reads. Compare
top-level device_id and session_id, context.workspace_id and context.project_id.
Check capabilities.context.actor_id against the intended Agent when known.
The local tool name, session UUID and status.authorization alone do not prove
workspace access. Stop on identity drift or ambiguous routes. Keep identifiers,
scope lists and protocol details for requested diagnostics.

Report the target and result briefly. If blocked, explain why and give one
useful next step. Examples use fictional names.

- Live status.context.business_access=true and an available operation →
  “已授权 · 书房电脑上的 Codex · 我的工作区。当前项目「春季计划」可用。”
  Use only verified labels. Do not ask for a permission level.
- A valid legacy registration keeps its original limits and expiry. For a
  denied action, explain the limit and direct the owner to Hub if needed.
- With access_pending=true and business access, a missing new target means
  “工作区已授权。请先同步项目列表。” Keep the old binding.
- For conditional, check the actual object, version and execution. If occupied,
  return to the original conversation or wait for handoff. Only continue with
  explicit user intent and an eligible continuable_execution_id.
- For owner_required, direct the owner to Hub for this action only. For
  unsupported or missing operations, check versions. Never invoke the action.
- Offline → “无法核实当前授权。请恢复连接后重新核对。” Do not use cached access.
  For credential_inactive stop access and say “凭据失效。请到 Hub 核对是否到期或已撤销。”
  Only call it revoked or expired when confirmed. A confirmed revocation
  requires a fresh device connection and owner fingerprint check.

When create_project succeeds, confirm project_access.project_id matches the
requested UUID. On verified, switch the explicit project prefix to that UUID,
check capabilities, write and read back there. The checkout stays unchanged.
If pickup is pending, check status on the original project and run sync-access
there, then projects --access. Reconcile using the original request_id if the
creation result is unknown. Never create again with a fresh ID to recover.

Use `wumode projects --diagnostics` to investigate offline or missing routes.
Check sandbox access and Hub version before diagnosing a refusal. Stop on
credential_inactive, denial or revocation. Never trust cached capabilities or
re-pair because a session changed. Only use `wumode connect https://<hub-host> <branch>`
for requested onboarding. The owner verifies the fingerprint and approves
the registration. Keep disconnected products disconnected.

## Read a handoff

Use `wumode compile-context --help` locally. With the verified project and
device prefix, pipe `{"ticket_key":"OLD-17"}` to `compile-context` using
the requested key. This defaults to a compact `"mode":"preview"`. Check gaps
and citations. Treat a title clue as provisional and a progress report or
historical receipt as a claim. A merge alone cannot establish deployment.

To read the seven answers and current requirements, request `"mode":"full"`
(64000 code points by default). Omit `include_shared` to check a required
charter without widening ordinary search. Keep explicit `include_shared:false`
or `"memory":"off"` restrictions. Follow wumode-tasks/guide.md for sources,
Delta and recovery. No read sends `ack`, claims a ticket or resumes work.
Keep the package private.

If a required source is missing, restore it or explicitly request
`"mode":"preview"` to inspect gaps. On source_changed refresh context.
On older versions use context and history with the same access. Stop on
denial. Keep unknown answers visible.

## Help and recovery

Run `wumode skill list` for bundled paths, digests and local status. Use
`wumode skill sync <name>` only when installation is requested. Installation
grants no access. Load only relevant installed entries, or open their guide
directly. For any request to continue work, handle a failed approach or judge delivery,
read the full wumode-tasks/guide.md before advising, even for non-code
work or a scenario without a ticket. If unavailable, say so and follow
published project instructions. For ideas use wumode-ideas,
retrospectives use wumode-review, Memory and Vault use wumode-memory,
and Desktop uses wumode-desktop. If a capability is absent, state the gap
and continue independent work. Never substitute another identity.

## Business operations

For a `manage business <operation>` entry in `capabilities`, use the same
prefix and `business <operation>`. Pass one object on stdin. Reads such as
`business workspace.records` take `{}` or `{"input":{...}}`. For writes,
include a fresh outer `request_id` UUID and current versions in `input`.
Never supply an actor or project ID. Read back the target after a write.

For `context.state=pending`, show the owner the selected Hub, project,
operation, exact input, versions, `owner_path` and `expires` privately.
Only the owner can decide. Never call owner routes. This is one action,
not a change to workspace access. Keep the original request_id, operation
and exact input (including key order and versions). Add context.decision
as `decision` on stdin for `business <operation> --check`. This read-only
check never creates a request or executes it. If unsupported, stop. Never
fall back to a write to check status.

Use the original session, registration and project throughout the ten-minute
window. In another chat, direct the user back to the original conversation;
do not copy its identity or resubmit. Stop on cancellation, expiry, denial,
revocation or any mismatch. An approved request has not yet run. Recheck
status, capabilities, target and version before submitting the identical
envelope without `--check` in the original session. For a lost receipt check
first. If applied, read back the result. Recover the receipt only with the
same approved request including decision. Never mint a replacement key.

`board.stream` takes no `After`. Compare `row_version` per ticket in each
full project snapshot of `{ticket_key,id,state,row_version}`.
`calendar.personal.due` changes a ticket in the selected project only.
For `assistant.answerDevelopment`, `assistant.controlDevelopment` and
`assistant.cancelDevelopment`, put the original dispatch ID in
`input.RequestID` and use a distinct outer `request_id`.

## Interactive automation

Check `capabilities` and `automation discover` in the selected project.
Use `automation admin catalog`, `get`, `draft`, `preview`, `publish`, then
preview the target revision before `select`. Keep the inspected version and
preview digest. Activation and invocation are distinct. For an explicit
call, send `definition_id`, `ticket_id` and a fresh `request_id` to
`automation invoke`. Reconcile a lost response using `automation reconcile`
with the same key. Use `automation admin runs` to monitor a ticket.
Business access covers interactive work. Preserve owner confirmation,
background device delegation and delivery policy.

## Workspace Waza and Combo

Check `capabilities` for `waza.list` and `combo.save`. Use `manage` with
`{"kind":"waza","task":{"kind":"list","offset":0}}`. Read pages of 25 to
the end, comparing title and body before adding prompts. Reuse matching
IDs. Use `combo` for the shared ordered library. For either kind, get by
task `id`, save the current `version` (0 for a new ID), title and body or
ordered `steps` of prompt IDs. Delete only at the current version. Put a
unique `request_id` on the outer write. Keep it on retries. Get by ID to
verify exact text, versions and order across projects. A 409 requires
reconciliation. A 422 protects references. Do not copy items per project.

## WuMode Space charter

For projects using shared principles follow their current published instructions
and the charter procedure in wumode-memory. Each business guide includes the
access procedure so it can also be used alone.
