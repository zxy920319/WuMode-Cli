---
name: wumode
description: WuMode CLI 连接、授权诊断与命令发现。
---

`wumode brief [--project SLUG] NUMBER...` directly, read-only. To execute use `wumode work NUMBER...` then review returned actions.

`describe OP [--schema]`, `guide access`, `guide handoff`, `guide doctor` (reuse run ID).

Verify requirements, ownership and access before writes. Keep device, session and route even on denial. Never request credentials. Verify readback. Keep uncertain payload and request ID (`guide recovery`). Pair or install only on request.

Per prompt `wumode --turn new …` then latest `--turn ID` (+ joins parallel IDs). Append final total line if present.
