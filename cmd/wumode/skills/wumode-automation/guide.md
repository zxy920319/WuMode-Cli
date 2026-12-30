<!-- topic automation -->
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

<!-- topic prompts -->
Use `waza list` or `combo list` with {} or {"offset":25}, get with {"id":"UUID"} and save with {"id":"UUID","request_id":"NEW_UUID","version":0,"title":"Title","body":"Text"}. For Combo replace body with steps, an ordered array of Waza UUIDs. Check verified and version on save.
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
