---
name: wumode
description: WuMode CLI 连接、授权诊断与命令发现。
---

`wumode brief 676 677` or `wumode brief --project hub 676 677`. No preflight or claim.

`wumode --help`, `commands --json`, `describe OP [--schema]` or `guide`. `guide access`, `guide handoff` or read-only `wumode guide doctor` (reuse run ID).

Before writes verify requirements, ownership, permissions and device. Keep session and route. Never request credentials or change identity after denial. Verify by readback. On uncertainty keep payload and request ID (`guide recovery`). Pair or install only on request.

Per prompt `wumode --turn new …` then latest `--turn ID` (+ joins parallel IDs). Append final total line if present.
