# WuMode client login

Build with `go build -trimpath -o wumode.exe ./cmd/wumode`. Run `wumode.exe doctor` in the current session.

Ordinary commands identify a stable session from `--session`, then `WUMODE_SESSION_ID`, then `WITCHUP_SESSION_ID`, then `CODEX_THREAD_ID`, then `ANTIGRAVITY_CONVERSATION_ID`, then `CODEBUDDY_SESSION_ID`. Credentials stay in the user config directory under DPAPI. New credentials are written to the `WuMode` profile directory. If that directory is absent, the client still reads the previous `Witchup` directory. `idea-draft`, `skill`, `doctor`, and `desktop` do not require a session. `--session` only declares identity. It cannot bypass device or project authorization.

DSH continues to use `wumode dsh` and the `dsh:session-<uuid>` authorization path.

Only connect when the owner asks: `wumode connect <HTTPS origin> <branch>`. Confirm the fingerprint, then let the owner select projects and scopes in Hub. Never put a token on the command line.
