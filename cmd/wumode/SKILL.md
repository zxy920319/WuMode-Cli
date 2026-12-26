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

Run `wumode projects --access` first. Match origin and project_id.
Prefer unified_device for new work within scope. When use_device_flag is
true, keep `wumode --device <device_id> --project <project_id>` on every
command, otherwise use `wumode --project <project_id>`. Check status.
A missing default slot, unavailable Hub or old CLI does not imply missing
consent. Check connectivity and the CLI version before onboarding.
For an existing default profile use `wumode status`. Verify project_id,
device_id, unified_device, expiry, project_scopes and workspace_scopes.
Resolve ambiguous targets before writes. Do not silently switch profiles.

On updated Hubs, projects --access picks up owner-approved additions on the
existing device and groups duplicate routes by managed_by. Preserve the
original device and project prefix of any existing execution. Use sync-access
on the selected project only for an explicitly approved pending delivery.
Reuse valid device consent across chats. Check each project and product
separately. Stop on denial, expiry or revocation. Only for requested onboarding
run `wumode connect https://<hub-host> <branch>` in the checkout. The owner
verifies the local fingerprint and selects projects and scopes in Hub.
Vault and Memory are opt-in. Never self-approve or re-pair on reuse.
If redemption was interrupted, check for orphan devices with the owner first.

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
