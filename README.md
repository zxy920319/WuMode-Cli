# WuMode-Cli

WuMode-Cli is the independent Witchup command-line client. It ships the `witchup` executable, official Skills, session identity, local device credentials, and the protocol types the CLI needs to talk to Hub.

Witchup-Hub remains the authority for the HTTPS protocol, permissions, and server-side checks. This repository copies the client-facing contract from Hub so the CLI can build and test without Hub source.

## Compatibility

- Source baseline: Witchup-Hub `9c8e3e49552c03516951942dc24854ec65a93a10`.
- Binary name stays `witchup`.
- Existing Windows device credentials, including `codex-device.dpapi`, remain valid.
- Session identity stays `--session`, then `WITCHUP_SESSION_ID`, then `CODEX_THREAD_ID`, then `ANTIGRAVITY_CONVERSATION_ID`. DSH stays on `witchup dsh`.
- Hub still contains `cmd/witchup` until a later Hub change removes the duplicate client.

Copied protocol packages:

- `internal/remote`
- `internal/desktop`
- `internal/core/repository`
- `internal/core/executioncontext`
- `internal/core/canonical`

When Hub changes the remote or Desktop wire format, update these copies from Hub and keep the compatibility tests.

## Build and test

```bash
go test ./...
go build -trimpath -o witchup.exe ./cmd/witchup
```

`go test ./cmd/witchup` skips the Docker Hub fixture unless `WITCHUP_TEST_REMOTE=1` and a Hub `cmd/core` tree is present. That integration journey still lives with Hub.

## Install

Do not replace an existing PATH `witchup.exe` unless you intend to switch the installed client. Build into a separate directory first, then run `witchup.exe doctor`.
