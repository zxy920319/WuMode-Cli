Use the existing authorized device and current chat session. For ticket reads
use `brief`, for execution review use `work`. Both check the route and access.
Read holds and exceptions. Only start authorized work after review.

For manual routing or diagnosis, match Hub, workspace and project in
`wumode projects --access-read-only`. Keep `--project ID` and prepend
`--device ID` if use_device_flag. Compare `status` and `capabilities --for OP`
on this route (top-level device_id and session_id, context.workspace_id,
context.project_id and expected context.actor_id). Stop on ambiguity or drift.

Report the verified target and result in the user's language. Give one next
step if blocked. Keep IDs for requested diagnostics.

- Available → “当前项目「春季计划」可用。” Use the actual project name.
  Only live context.business_access covers future projects. Honor existing
  limits and expiry. For access_pending with business access, sync projects.
- Conditional → check object and version. Wait for the owner or handoff.
  Take over only on explicit request with an eligible continuable_execution_id.
- owner_required → refer this action to the owner in Hub. For unsupported
  or missing operations check versions. Never invoke them.
- Denied or credential_inactive → stop. “请到 Hub 核对是否到期或已撤销。”
  Never retry as another identity. Offline or missing route → verify sandbox,
  Hub version and `projects --diagnostics`. Never rely on cached access.
  Reconnect only on request, with owner fingerprint verification. A new
  chat does not require pairing. Keep disconnected products disconnected.

After create_project verify project_access.project_id before switching
the project prefix. Check capabilities and read back there. Keep the checkout.
If pending, use status and sync-access on the original project, then
`projects --access`. Unknown result → reconcile with the same request_id.
