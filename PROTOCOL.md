# Protocol boundary

WuMode client is a client. Hub owns request validation, authorization, and stored state.

The CLI sends the same `/remote/v1/` HTTPS contract Hub already accepts:

- `WuMode-Version: 1` and `WuMode-Native`, with `Witchup-Version: 1` and `Witchup-Native` still sent only as compatibility and still accepted on read
- project and native session fields added by the CLI
- existing device grants and DPAPI profiles
- Desktop `/remote/v1/desktop/` operations from `internal/desktop`

This repository vendors the client-facing types so `go test` and `go build` do not import Hub. A copied type is a compatibility snapshot, not a second protocol authority. If Hub and this snapshot disagree, Hub is correct and the client copy must be updated.

The Hub Docker journey in `cmd/wumode/remote_windows_test.go` compiles Hub `cmd/core` from `WUMODE_TEST_HUB_ROOT`. The previous `WITCHUP_TEST_HUB_ROOT` name is still accepted. Run it from this repository only when that Hub fixture is available.
