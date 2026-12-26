# Protocol boundary

WuMode client is a client. Hub owns request validation, authorization, and stored state.

The CLI sends the same `/remote/v1/` HTTPS contract Hub already accepts:

- `WuMode-Version: 1` and `WuMode-Native`, with `Witchup-Version: 1` and `Witchup-Native` still sent only as compatibility and still accepted on read
- project and native session fields added by the CLI
- existing device grants and DPAPI profiles
- Desktop `/remote/v1/desktop/` operations from `internal/desktop`

This repository vendors the client-facing types so `go test` and `go build` do not import Hub. A copied type is a compatibility snapshot, not a second protocol authority. If Hub and this snapshot disagree, Hub is correct and the client copy must be updated.

The Hub Docker journey in `cmd/wumode/remote_windows_test.go` compiles Hub `cmd/core` from `WUMODE_TEST_HUB_ROOT`. The previous `WITCHUP_TEST_HUB_ROOT` name is still accepted. Run it from this repository only when that Hub fixture is available.

## Capability discovery

`wumode capabilities` takes no input. It uses the existing checkout or explicit
device/project selection. It does not pair, pick up grants, update the slug cache,
record execution state or retry a refusal under a different identity.

1. Read `status` and check the selected device and project. Only a Hub with
   `context.capabilities_version: 1` receives the second request.
2. Send `{"kind":"capabilities"}` to `manage` with the usual project and native
   session metadata and no idempotency key. Verify the same session, device,
   workspace and project before returning any operations.
3. On success, consume `session_id`, `device_id` and `context`. The latter contains
   `protocol_version: 1`, `workspace_id`, `project_id`, `actor_id` and `operations`,
   keyed by operation name. Each operation has a `target` (workspace or project)
   and a `status`. Use `entry` as a route description when present. Do not execute
   it as shell code. Every non-available operation includes a `reason` and `next`.

| Operation status | Meaning |
| --- | --- |
| `available` | The current identity has the indicated entry. Hub authorizes the actual request again. |
| `denied` | The entry exists but the current identity lacks a required right. |
| `unsupported` | This operation has no Agent entry. |
| `owner_required` | The owner must decide or perform the action. |
| `conditional` | Check the target's state or other business prerequisites. |

For a failed query, the CLI exits 1 and writes only `status` and `next` to stdout.
`unauthorized` covers an unknown credential or a denied grant. Hub may explicitly
identify a revoked, expired or ended credential as `credential_inactive`.
`offline` indicates a failed connection, `unavailable` a service error and
`unsupported` a missing protocol. `target_mismatch` indicates inconsistent targets.
`unconfigured`, `unresolved` and `invalid_response` indicate missing local setup,
ambiguous discovery and malformed responses respectively. Run
`wumode projects --diagnostics` to check routes without picking up grants.

On Windows, run `go test ./cmd/wumode -run TestCapabilities -count=1 -v` for
a TLS fixture with isolated profiles. Set `WUMODE_TEST_CLIENT_EXE` to an absolute
binary path to exercise the compiled command and print a sample report.

## Optional Codex activity on Windows

A trusted, project-specific command hook may pipe its JSON directly to
`wumode --device DEVICE_UUID --project PROJECT_UUID activity codex`.
Use an existing project grant with execution reporting enabled. The native
session UUID comes from stdin and must agree with any explicit session
and CODEX_THREAD_ID. The hook does not grant access or install itself.
Keep the existing session-start project binding separate.

Only lifecycle kinds and opaque turn, child or call aliases enter the
activity queue. Input is limited to 2 MiB. A SessionStart starts a new
generation. Submission records contact only. A model request or tool
callback signals work, PermissionRequest signals approval, Stop and
Interrupt stop a round, and SessionEnd ends the observation. Activity
expires after 60 seconds without a new signal. Never infer task completion.

Use the same device and project with `--session SESSION_UUID` and
`activity status` for last local observation, last accepted receipt,
sequence and pending count. Zero timestamps mean no evidence. An empty
hook response does not imply delivery. The DPAPI journal holds up to 512
pending records per grant and session. The hook prioritizes the current
event and attempts one older event on success. Run `activity sync` to
retry remaining events with their original IDs. This sends only
`activity_observe` requests and stops at the first unconfirmed receipt.
A new grant cannot replay a previous grant's queue. No business commands
are retried. Re-enable collection only after resolving an access denial.
