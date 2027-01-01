---
name: wumode-tasks
description: WuMode 工单、待办、接续与里程碑交付。
---

`wumode brief 676 677` or `wumode brief --project hub 676 677`. No preflight or claim. Recap via `brief --ticket KEY --intent resume`. Compare only on request.

For requested work use `wumode work NUMBER`. Review holds and exceptions before action. Keep project, device and session (`guide access`). Deck owns its runs.

Write only contribution, exclusions and observable checks. Cite inherited rules (`guide decisions`). For requested backlog use `ticket create` with {"title":"Review","state":"backlog","object_id":"NEW_UUID","request_id":"NEW_UUID"}. Verify key, parent and state. Never auto-claim. Keep payload and key on uncertain delivery.

Use `wumode guide TOPIC` as needed. Distinguish merge, runtime and human acceptance. For `history --recent 6 --ticket KEY` repeat filters with `--cursor`.

Per prompt `wumode --turn new …` then latest `--turn ID` (+ joins parallel IDs). Append final total line if present.
