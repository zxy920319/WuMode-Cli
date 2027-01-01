---
name: wumode-tasks
description: WuMode 工单、待办、接续与里程碑交付。
---

Read numbered tickets directly with `wumode brief 676 677` or `wumode brief --project hub 676 677`. Replace numbers. No file, Skill, status or project-list preflight. Never claim on read.

Keep project, device and session (`guide access`). Deck owns Deck-managed runs. Verify permission, ownership and current requirements before writes.

For a read-only recap use `brief --ticket KEY --intent resume`. Only compare candidates on request.

For a requested backlog item use `ticket create` with {"title":"Review","state":"backlog","object_id":"NEW_UUID","request_id":"NEW_UUID"}. Generate two fresh UUIDs. Check key, parent and state. No auto-claim. Keep payload and key after uncertain delivery.

Read one `wumode guide TOPIC` or guide.md section as needed.

- `guide decisions` for design, planning, execution, requirements, move
- handoff for delta, resume for explicit continuation on the same device, delegation, hooks, milestone
- completion, closure, delivery. Separate implementation, merge, runtime and human acceptance.
- publications, recovery, work

Use `history --recent 6 --ticket KEY` with optional type, since or search. Repeat filters with `--cursor`.