# Session hooks

WuMode needs one thing at an Agent session's start: identify the checkout in the
already-authorized project and return a very short pointer. Harness hook payloads
and registration files differ. The harness facts live in one place,
[`cmd/wumode/hooks/catalog.json`](../cmd/wumode/hooks/catalog.json), and the
normalized entrypoint owns the rest.

The catalog was transcribed on 2026-12-25 from
[o11y-dev/opentelemetry-hooks](https://github.com/o11y-dev/opentelemetry-hooks)
at commit `946a9c403e948f9d2ba7ad0d61bcc166ad6c22e2` (MIT). That project's
telemetry runtime, Python requirement, capture policy and OTLP exporters are
not dependencies of WuMode.

## Command contract

```text
wumode hook list
wumode hook session-start --harness cursor
wumode hook session-start --harness dsh --agent-session <id> --cwd <path>
```

`wumode hook` is sessionless. A harness adapter supplies the session id and cwd;
the command parses only the fields listed in its catalog row and invokes the
read-only project resolver with a four-second deadline. Only project read access is needed. It never writes checkout configuration. It does not call `next`, create a ticket,
load `ticket-rubric`, claim/start work, call `connect`, or store credentials.

The short pointer is capped at 800 characters. For Cursor it is the only field
in stdout:

```json
{"additional_context":"WuMode ready: project_id=<uuid>; next: wumode --session cursor:<conversation-id> next"}
```

Cursor's conversation id is only present in hook stdin. The pointer therefore
carries an explicit `--session cursor:<id>` prefix. Engines invoke WuMode with
that prefix for the rest of the session; no global "current session" file is
written. Later messages must not drop the prefix.

For DSH the response is a small structured object with `status`, `project_id`,
`next` and `additional_context`:

```json
{"status":"ready","project_id":"<uuid>","next":"wumode next","additional_context":"WuMode ready: project_id=<uuid>; next: wumode next"}
```

DSH's shell already exposes `DSH_SESSION_ID`; the plugin passes the specific
Agent's id to avoid depending on a host-wide value. DSH ids and the existing
`DSH_SESSION_ID` resolve to the same deterministic shared-device UUID session.

An init failure is not a successful pointer. The hook returns exit 0 with only
a short `WuMode not ready: status=<status>; next: ...` context so the harness
session can continue and the Agent sees the concrete next step. Invalid
payloads, an unknown/unimplemented harness, or an unsafe session token fail
closed with an error.

## Current adapters

| Harness | Entry | State in this release |
|---|---|---|
| Cursor | `sessionStart` command hook, native stdin -> `additional_context` | Implemented and covered by tests |
| DSH | native plugin `agent/created` -> `wumode hook session-start --harness dsh` -> `agent.inject()` | Implemented; see `integrations/dsh/wumode-session` |
| Claude Code, GitHub Copilot, Gemini CLI, Codex, Antigravity | external command hooks named in the catalog | Catalogued only in this release; envelopes are not verified or implemented |
| Windsurf, OpenCode | upstream bridge has no registered SessionStart event | Catalogued with no support claim |

For an external harness, a future adapter is added by recording its source and
fields in the catalog, implementing its stdin/output envelope and registration
writer, adding a fixture-backed test, and only then changing its status to
`implemented`. The hub of shared contract is the Go hook command; not each
harness-specific installer.

## DSH native adapter

DSH does not use an external SessionStart command hook. The bundle at
[`integrations/dsh/wumode-session`](../integrations/dsh/wumode-session) listens
to DSH's host `agent/created` event, runs the public hook command with that
Agent's id and `agent.session.header.cwd`, then calls `agent.inject()` with
one message for that Agent only. The message source is `wumode-session`. The
CLI call has a five-second timeout; missing CLI, timeout and init errors inject
a short `WuMode not ready` line instead of making Agent creation fail. An Agent
without a cwd is left untouched.

Install the local bundle through DSH's plugin manager. The plugin needs the
new `wumode` command on `PATH` (or `WUMODE_CLI` pointing at it).

## Known limits

- Hooks are advisory pointers. They do not force a model to open a ticket or
  load ticket-rubric.
- Only SessionStart is in scope. The catalog records upstream facts; it does
  not imply all upstream hook events or telemetry support.
- Cursor's id transport is in the returned context, not the process environment.
  A model that drops the `--session cursor:<id>` prefix will get no session.
- External harness payloads can add fields. Adapters must extract only the
  identified fields and never copy the full payload into model context.

Cursor discovery expects an absolute workspace path. Multiple roots, a relative
path, or a working directory outside the declared root produce a selection
hint. Open one project to retry. A subdirectory inside that root is valid.

## Repairing the legacy Cursor hook

From the installed CLI run wumode hook repair-cursor --plan. Inspect the
target and CLI path. Use --apply PLAN with that digest to replace just the
known deleted PowerShell wrapper. Open a fresh conversation to verify the
project hint. Use --rollback PLAN with the same executable to restore the
backup if the hook file has not changed. Conflicts require a fresh review.

The DSH plugin resolves WUMODE_CLI first, then the per-user installation
under .local/bin, then PATH. A missing working directory skips discovery.
## Memory at handoff

The ready pointer reminds Cursor and DSH sessions to check the Memory skill.
There is no implicit Memory call or transcript capture in the hook.
Without a hook use the same commands explicitly. After memory status,
pass {"Action":"reviews"} to memory work. A completed execution with
not_triggered has no recorded review. For a real check, send Action review
with Event equal to the execution UUID, a fresh RequestID and the actual
Outcome. Use a stable reference for work without a ticket. Empty and skipped
are different from failed. If the task result is already saved and this step
fails, report Memory as pending without resubmitting the task.
