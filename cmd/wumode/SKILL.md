---
name: wumode
description: WuMode CLI 连接、授权诊断与命令发现。
---

Read via `wumode brief 676 677` or `wumode brief --project hub 676 677`. Replace numbers. No preflight or claim.

Use `wumode --help`, `commands --json`, `describe OP [--schema]` or `guide`. See `guide access`, `guide handoff` or read-only `wumode guide doctor` (reuse run ID).

Before writes verify requirements, ownership, permissions and device. Keep session and route. Never request credentials or change identity after denial. Verify by readback. On uncertainty keep payload and request ID (`guide recovery`). Pair or install only on request.

仅宿主实测时附末行「WuMode · 本轮送入模型 N 个字符」，否则省略。
