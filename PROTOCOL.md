# Protocol boundary

WuMode-Cli is a client. Witchup-Hub owns request validation, authorization, and stored state.

The CLI sends the same `/remote/v1/` HTTPS contract Hub already accepts:

- `Witchup-Version: 1`
- project and native session fields added by the CLI
- existing device grants and DPAPI profiles
- Desktop `/remote/v1/desktop/` operations from `internal/desktop`

This repository vendors the client-facing types so `go test` and `go build` do not import Hub. A copied type is a compatibility snapshot, not a second protocol authority. If Hub and this snapshot disagree, Hub is correct and the client copy must be updated.

The Hub Docker journey in `cmd/witchup/remote_windows_test.go` still compiles Hub `cmd/core`. Run it from Witchup-Hub, or from this repository only when that Hub fixture is available.
