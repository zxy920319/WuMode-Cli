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

Check the requested device, execution, expiry and scope of the specific
desktop delegation. A Hub or Vault grant does not authorize Desktop. Verify
installed client support and the current project contract before using
`wumode desktop`. Do not infer completion from an offer, a receipt or a
cancel request. Reconcile the original attempt before retrying. Do not repeat
a one-shot action, change devices or claim an external process has stopped
without evidence. Report unavailable capabilities and proceed with independent
work within scope.
