# WuMode session hook for DeepSeek Harness

This local DSH bundle is the native DeepSeek Harness adapter for WuMode's
session-start hook. On `agent/created`, it runs the same public CLI entrypoint
used by external harnesses:

```text
wumode hook session-start --harness dsh --agent-session <agent.id> --cwd <session cwd>
```

The CLI performs the normal `wumode init` binding for that workspace and returns
one short `additional_context` pointer. The plugin injects that pointer into the
specific agent's next model request with `agent.inject()`. It uses a private
`wumode-session` message source and does not wake an idle agent.

## Limits

- Requires `wumode` on PATH. `WUMODE_CLI` may point to another executable.
- The CLI call has a five second timeout. Missing CLI, timeout and init failures
  add a short "WuMode not ready" pointer instead of blocking agent creation.
- It only runs init and returns a pointer. It does not call `next`, create or
  prepare tickets, load ticket-rubric, claim work, connect an account, or load
  skills.
- If the session header has no cwd, the plugin does nothing.
- This adapter depends on DSH's host plugin events, not an external command hook.
  The single source for harness facts and support status is
  `cmd/wumode/hooks/catalog.json` in WuMode-Cli.
