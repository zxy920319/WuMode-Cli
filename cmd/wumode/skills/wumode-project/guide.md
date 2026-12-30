<!-- topic project -->
## Device and project

Run `wumode init` once for a new checkout or Agent. It resolves an authorized
Hub project, checks the scopes needed to start and finish tickets, and writes the
local `.wumode/config.json` identity without storing credentials. For questions use
`brief --intent overview` or `overview`. Only for requested changes, check current
instructions, then use `next` for candidates and verify context, ownership and
dependencies. For optional local hints see `wumode guide onboarding`. On failure,
follow the `Next step:` on stderr. List authorized candidates with
`wumode init --list`, then use `wumode init --project-id <uuid>` to pick one and
`--relink` only to deliberately replace an existing binding. Init never creates
a project, pairs a device, or grants access.

When opening a new ticket, `wumode start --new "<title>"` creates a draft and
returns its key. Read the bundled `ticket-rubric` skill, then send the
reviewed description, scope, and criteria to `wumode prepare <key>` as JSON on
stdin. Run `wumode start <key>` only after prepare reports `ready: true`. Ask
the owner about real product choices instead of inventing requirements.

## Creating a project

For `project create` use the fields below without kind or row_version. Keep the original route and check project_access before switching.

When asked to create a project, find a project_create=true entry in the
intended workspace before selecting a profile. Prefer the authorized Hub
project for workspace creation when several routes qualify. Resolve a
slug-only checkout against the WuMode Memory project registry. Confirm status.context.workspace_scopes["project:create"]
on that prefix. Send manage JSON with kind=create_project, fresh object_id
and request_id UUIDs, row_version=0, title, source (unique key matching
^[A-Z][A-Z0-9]{1,15}$) and summary. Keep the IDs for reconciliation.
Report project_access and verify the operation on the new project. A prior
business decision covers new projects. Legacy creation rights alone do not.

<!-- topic relocation -->
### When the user requests a Hub address change

Keep the explicit project and original device prefix. Use `hub location` to
inspect this CLI profile locally. Before the old service leaves, save its
authenticated identity with `hub remember <old-origin>` only on a trusted
connection. Preview `hub relocate <old-origin> <new-origin>` and verify the
scope. Apply the same command with `--confirm` only for an authorized move.
Check location, status, projects --access-read-only and the original execution.
Never send credentials to an unverified candidate. Missing trust requires
verification at the original address or fresh owner pairing. No fallback to
another device. Preserve unknown requests and reconcile via context and history
before replay with the original ID. For an authorized multi-product move, preview
`hub products OLD NEW` and inspect each result before adding `--confirm`.
Retry a single failed product with `hub products OLD NEW memory --confirm`
or the corresponding vault command. A zero exit can include partial failure.
Refresh Deck separately and check its actual connection before declaring success.
