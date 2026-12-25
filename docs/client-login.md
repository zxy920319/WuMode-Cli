# WuMode client login

Build with `go build -trimpath -o wumode.exe ./cmd/wumode`. Run `wumode.exe doctor` in the current session.

Ordinary commands identify a stable session from `--session`, then `WUMODE_SESSION_ID`, then `WITCHUP_SESSION_ID`, then `CODEX_THREAD_ID`, then `ANTIGRAVITY_CONVERSATION_ID`, then `CODEBUDDY_SESSION_ID`. If none is set, `DSH_SESSION_ID` is accepted as the final fallback and its shared-device session maps to the same deterministic UUID namespace as other non-Codex agents. Credentials stay in the user config directory under DPAPI. New credentials are written to the `WuMode` profile directory. If that directory is absent, the client still reads the previous `Witchup` directory. `idea-draft`, `skill`, `doctor`, and `desktop` do not require a session. `--session` only declares identity. It cannot bypass device or project authorization.

`wumode dsh` and the `dsh:session-<uuid>` path remain available for existing per-project DSH profiles.

Only connect when the owner asks: `wumode connect <HTTPS origin> <branch>`. Confirm the fingerprint, then let the owner select projects and scopes in Hub. Never put a token on the command line.
