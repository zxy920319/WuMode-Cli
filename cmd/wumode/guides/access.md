Run `wumode projects --access-read-only` first. Match origin, workspace_id and project_id.
Use `wumode --device <device_id> --project <project_id>` if use_device_flag is
true, otherwise `wumode --project <project_id>`. Keep this prefix for every
command. For a live execution keep its original device. Reuse an approved
device across chats and restarts, with the current chat's own session ID.

Check `status` and `capabilities --for OP` on that target. Use full capabilities on older clients. Verify device_id, workspace_id,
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
