# Agent onboarding

`wumode init` is the first command a new coding Agent runs in a checkout. It is
idempotent, makes no project or access changes in Hub, and keeps credentials out
of the repository.

## Flow

1. The checkout is identified from `.wumode/config.json`, an existing
   `.wumode/project.yaml`, `--project-id`, or the Git `origin` matched against
   the projects already authorized for this Agent's device.
2. `wumode init` verifies that the current session can use the project and has
   the project scopes needed for the ticket loop: `read`, `plan:write`, `claim`,
   `execution:start`, `execution:report`, and `execution:complete`.
3. It atomically writes `.wumode/config.json`:

   ```json
   {
     "schema_version": 1,
     "hub_url": "https://hub.example",
     "project_id": "00000000-0000-0000-0000-000000000000",
     "slug": "demo"
   }
   ```

   `slug` is an optional local alias, not a Hub project field. `project_id` is
   authoritative. Tokens remain in the user config directory under the existing
   DPAPI profiles.
4. On success stdout contains one short JSON object, for example
   `{"status":"ready","project_id":"...","next":"wumode next"}`. The next field
   remains for scripts. For questions read `wumode brief --intent overview` only
   (older clients can use `overview`). For requested changes check published
   Instructions, then use `wumode next` to list candidates. It suggests no start.
   Verify the selected ticket's goal, ownership, context and dependencies.

## Optional checkout hints

Use `wumode setup --plan` in a Git checkout. For a known binding run
`wumode setup --project-id UUID --plan` and repeat the same flags with
`--apply DIGEST` in place of `--plan`. Check the project and managed content
before applying. Local configuration is not proof of Hub access. Recheck
published revisions at session start and before writes. Conflicts, a changed
binding or a changed file require a fresh preview. Without a CLI, check the
project in Hub. When offline, limit work to available local context and
identify unverified assumptions.

`wumode setup --suggest` is a separate offline read. It checks fixed signals in
root README.md, AGENTS.md, CONTRIBUTING.md, test.py and main_test.go. Inspect
each source before transferring an appropriate suggestion to a Hub draft.
No source lines are copied, no commands run and no draft is published.

## Creating and preparing a ticket

`wumode start --new "<title>"` creates an unprepared draft and stops. It returns
the new ticket key and says to read the bundled `ticket-rubric` skill; it does
not claim or start the draft.

Read the draft with the ticket-rubric rules. If the request has no real product
ambiguity, supply the minimal description, scope, and verifiable criteria to:

```text
wumode prepare WI-123
```

The command reads one JSON object from stdin:

```json
{
  "description": "What outcome this ticket delivers",
  "scope": ["The bounded result"],
  "out_of_scope": ["What this ticket does not change"],
  "criteria": ["An observable result that proves delivery"]
}
```

`wumode prepare` does not invent requirements. If ticket-rubric finds a real
product choice, ask the owner before preparing; leave the ticket as a draft
when the answer is unknown. After prepare reports `ready: true`, run
`wumode start WI-123` to claim and start it.

Business errors exit 1. stdout contains a structured result and stderr includes
an explicit `Next step:` line. In particular, `wumode init` never calls
`wumode connect` automatically: pairing creates a device and needs owner
consent in Hub.

## Manual selection and relinking

Use `wumode init --project-id <uuid>` to choose among already authorized
projects. If `.wumode/config.json` points to another project, init refuses to
overwrite it unless `--relink` is also supplied. Before relinking, the CLI
checks local execution records against Hub and blocks when a ticket is still
`in_progress` or `blocked`.

`wumode init --list` is the read-only candidate query used by Deck. It returns
only projects the current session can already access, together with their Hub
origin and, when the CLI can read it, the repository name. Listing candidates
grants no access and writes no config.

`wumode init --non-interactive` is accepted by the Agent-facing command and does
not prompt. A stable session identity is still required; unsupported harnesses
must provide one through `--session` or `WUMODE_SESSION_ID`. Init does not
manufacture an identity.

The command does not change a Git remote, a Hub repository setting, or a Hub
workspace binding's recorded local path. Those are separate, team/device-level
records.
