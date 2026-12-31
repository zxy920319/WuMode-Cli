Windows only. Run `deck status` for MSI diagnostics. The verified field confirms the official signed Deck product at the registered version. Updates require no manual enrollment. If verification fails, repair the official MSI. Existing permissions and revocations still apply. Never ask for secrets or select another executable. Use `deck capabilities` for the verified local session. Close competing hosts before standalone queries. The task attach path requires the existing host.

Read `deck workspace trees|sessions|hub`, `deck usage`, `deck task instances` or `deck task context`. For one context, pipe {"cursor":[16 integers]} from recent. Set remote=true only for an explicitly requested Hub check. For `deck task binding` pipe the exact workspace_id, project_id, device_id, use_device_flag, agent (codex), operation and optional ticket_id. Never claim a Deck-managed task. See `guide local-task` for submit, status, cancellation and recovery.

Read `deck storage roots|snapshots|status|space|duplicates`. For a page send {"scan":N,"offset":N} from the current complete snapshot. For a read-only metadata scan send {"choice":[16 integers]} from roots to `deck storage scan`. Only the owner can approve the saved root. Ctrl+C requests cancellation. Reconcile status and snapshots after an interruption. Partial, failed, cancelled and complete are distinct. For content verification use `deck storage verify` with {"scan":N} and fresh approval. Read `guide local-cleanup` before any cleanup and `guide resources` for local resource controls.

## Doctor repair agent

Read `deck agent status`. Check the advertised repair_agent and repair_select
actions and the workspace result, including revision, local executor, scope,
expiry and destination. For `deck agent select` send
`{"request_id":"NEW_UUID","revision":0,"action":"codex"}` using the current
revision. Actions are default, codex, disable and revoke. A selection clears
prior tool consent. Only the owner can allow the limited repair tool in
Deck. Keep the same request ID on a lost reply and read status again.
Program repairs remain available with no agent.
