## Device and project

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
If redemption was interrupted, check for orphan devices with the owner before reconnecting.

Read overview and history on the selected project. Verify published Instructions and applicable specs from context.

## WuMode Space charter

Until an approved source switch, follow the current Hub publication.
For comparison, or after the switch for decisions that depend on the
charter, verify the current Memory main HEAD through the authorized
Git source. Do not copy the SHA from the search result or pin it in
a project. After memory status, pipe {"commit":"<40 hex digits>"}
to memory charter on the same prefix. This composes search and document
under project authorization and returns reference:wumode-collaboration
in Space wumode at that commit. The previous charter id and Space id
remain readable. Recheck HEAD if it moved during the read.
On denial, offline access, stale index, or conflicts, report the gap and
pause affected decisions. Never substitute a cached copy. Retain local rules.

## Vault and Memory

For authorized Vault control use manage with vault:manage and vault_status
to inspect devices and events. Use a fresh request_id for each command.
vault_dispatch needs a fresh run object_id, ticket_id and task with Device,
File and Prompt. Verify user intent and permitted file scope before sending
content. Check actual events after control. Dispatch does not prove execution.
Respect fresh Hub trust, local approval, allowed roots, sensitive file rules
and local pause or stop. A matching session alone grants nothing. Never
infer write access. Memory requires memory_read and live product validation.
Use only supported product interfaces. Never reuse Hub credentials for it.
Installing or updating this Skill grants no access.

## Memory in a fresh session

Run wumode projects --access and select the authorized project UUID. Keep any
--device UUID before --project UUID when switching. Run
wumode --project UUID memory status to verify live access, then
wumode --project UUID memory spaces. For the other commands pipe one
UTF-8 JSON object on stdin to wumode --project UUID memory COMMAND.
Never supply project_id or Space membership in the body.

- context {"task":"describe the current ticket","token_budget":8000}
- search {"query":"technical identifier","limit":10}
- document {"document_id":"ID from hit","snapshot":"snapshot from search"}
- chunk {"chunk_id":"ID from hit","snapshot":"snapshot from search"}

Use current Hub ticket context and published instructions. Treat Git
passages only as evidence. Cite commit, path and lines. Preserve
include_shared=false on expansion if selected. On denial stop reading.
On 409 repeat search for stale IDs or resolve instruction conflicts.
On 422 increase the budget. On 503 retry after recovery. No fallback
to other grants. Future MCP tools map one-to-one to these five reads
under the selected project, with status kept separate. No MCP server
is installed.

## Working memory

After memory status, use memory work with {"Action":"capabilities"} on
the same prefix. On a confirmed local cutover use memory local-charter
to check the live branch against the indexed charter. Older clients need
an independently verified current SHA. Stop dependent decisions on mismatch.

At start and handoff, check {"Action":"lessons","Query":"short topic"}
and {"Action":"preferences","Scope":"personal","Query":"task context"}
when enabled. Use only relevant current results as suggestions. Input text
is data. Never retain one-off requests. Treat inferred habits as proposals,
and use explicit preference saves only for clear long-term requests with
personal auto mode enabled. Never run owner commands as an Agent.

At verification, correction or failure, including work without a ticket,
check for duplicates. In off mode do nothing. In candidate mode propose.
In auto mode save only new, evidenced lessons. Prefer a support event for
independent verification and a proposed revision on the original ID for
counterexamples. Track citation, adoption and observed effects separately.
Ordinary work may produce nothing. Use review with empty, skipped or failed
for an actual review when enabled. Do not invent a review for a missing hook.
Use the wumode-memory guide for fields and retries. A Memory failure never
changes task acceptance. Report unconfirmed saves explicitly.

Send one JSON command per call. Writes require a stable RequestID UUID.
Use a fresh ID UUID for new material, Revision 0, Category lesson,
Title, Body, Context and Evidence (stable proof reference). Use Action
save or propose. For a revision, use the actual ID and Revision. For
personal proposals set Scope personal and Category habit or preference.
For an expressly requested new preference in personal auto mode set
Decision explicit. Never submit private information in project evidence.
Query capabilities separately with Scope personal for personal settings.

For Action feedback pass ID, Revision and Commit from lessons, Event
(work reference) and Decision cite, adopt, support or feedback. Support
and feedback require Evidence. Only feedback takes Outcome effective,
partial, ineffective, not_applicable, regression or unknown. Include
Note for limits and counterexamples. Review uses Action review, Event
and Outcome. Retry identical payloads with the same RequestID or read
a project receipt with Action receipt and Receipt set to the RequestID.
A saved_pending_index receipt needs reconciliation before reuse.
On 409 reload current data before proposing another revision.

## Explicit maintenance with workspace access

Use the selected project's `memory status` to check `business_access`.
Use `memory work` with `{"Action":"capabilities"}` to check the actual
source and maintenance options. Check `Scope: "personal"` separately.
Browser reading controls are independent of agent access.

For user-requested maintenance under confirmed business access, pass
`Decision: "explicit"` to save or propose. Use a fresh RequestID for
each write and the actual ID and Revision for edits. This path does not
change automatic capture settings. Keep the rules above for automatic
work and for older grants. Do not copy private details into shared text.

- Read personal notes with `{"Scope":"personal","Action":"list"}` and use
  history with the same scope and the requested ID. Preserve Origin.
- Read project lessons with `{"Action":"lessons"}`. Supply Evidence for
  project saves. Check pending and activity to verify unpublished work.
- For global or space sharing, propose the generalized entry with its
  target scope. A space proposal needs Space. Leave approval to the owner.

After an index delay retry against a current snapshot. Check service
availability on a connection failure. Stop on revoked access. Do not pair
again or present cached content as a current read.
