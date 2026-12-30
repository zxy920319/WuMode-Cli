---
name: wumode
description: WuMode CLI 连接、授权诊断与命令发现。
---

Use `wumode --help`, `commands --json`, `describe OP [--schema]` and `guide` offline. Read only the topic needed.

Match workspace, project and device via `projects --access-read-only`. Keep the same session and route. Check `status` and `capabilities --for OP` before acting. Use `guide access` for identity or permission questions. Follow prerequisites and owner decisions. Never request credentials or switch identities after denial.

Use `brief` or `brief --ticket KEY` to locate work. Read current requirements and context before writes. For a handoff see `guide handoff`. Confirm actual results by readback. On uncertain writes keep the request ID and payload and see `guide recovery`. Older clients can use full capabilities, overview and context. Installation or pairing needs a request.

For diagnosis or repair only, read `wumode guide doctor`. Keep checks read-only. Reuse the run ID across entry points and verify the original operation.
