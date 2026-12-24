# WuMode client login

Build with `go build -trimpath -o wumode.exe ./cmd/wumode`. Run `wumode.exe doctor` in the current session.

Ordinary commands identify a stable session from `--session`, then `WUMODE_SESSION_ID`, then `WITCHUP_SESSION_ID`, then `CODEX_THREAD_ID`, then `ANTIGRAVITY_CONVERSATION_ID`. Credentials stay in the user config directory under DPAPI. `idea-draft`, `skill`, `doctor`, and `desktop` do not require a session. `--session` only declares identity. It cannot bypass device or project authorization.

DSH continues to use `wumode dsh` and the `dsh:session-<uuid>` authorization path.

Only connect when the owner asks: `wumode connect <HTTPS origin> <branch>`. Confirm the fingerprint, then let the owner select projects and scopes in Hub. Never put a token on the command line.
