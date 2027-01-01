---
name: wumode-tasks
description: WuMode 工单、待办、接续与里程碑交付。
---

Read only: `wumode brief 676 677` or `wumode brief --project hub 676 677`. Replace numbers. No preflight or claim. Recap: `brief --ticket KEY --intent resume`. Compare candidates only on request.

For requested work use `wumode work NUMBER`. Review holds and exceptions before the returned action. Keep project, device and session (`guide access`). Deck owns its runs.

Write only the ticket's contribution, exclusions and observable checks. Cite inherited rules (`guide decisions`). For requested backlog use `ticket create` with {"title":"Review","state":"backlog","object_id":"NEW_UUID","request_id":"NEW_UUID"}. Verify key, parent and state. No auto-claim. Keep payload and key after uncertain delivery.

Read one `wumode guide TOPIC` as needed. Planning or execution, requirements, move, handoff, resume, delegation, hooks, milestone, recovery, completion, closure or delivery. Distinguish merge, runtime and human acceptance. For history use `history --recent 6 --ticket KEY`, repeating filters with `--cursor`.
