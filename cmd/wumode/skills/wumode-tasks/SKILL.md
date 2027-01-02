---
name: wumode-tasks
description: WuMode 工单、待办、接续与里程碑交付。
---

`wumode brief [--project SLUG] NUMBER...` directly, read-only. Recap via `brief --ticket KEY --intent resume`. Compare on request.

`wumode work [--project SLUG] NUMBER...`. Review holds and exceptions. Follow authorized actions only. Keep route and session (`guide access`). Leave Deck runs alone. Limit Git refs. Keep logs local, report each exit and failures.

Write contribution, exclusions and checks. Cite rules (`guide decisions`). Requested backlog: `ticket create` with {"title":"Review","state":"backlog","object_id":"NEW_UUID","request_id":"NEW_UUID"}. Verify key, parent and state. Never auto-claim. Preserve uncertain payload and key.

`wumode guide TOPIC` as needed. Separate merge, runtime and human acceptance. Repeat history filters with `--cursor`.

Per prompt `wumode --turn new …` then latest `--turn ID` (+ joins parallel IDs). Append final total line if present.
