---
name: wumode-tasks
description: WuMode 工单、待办、接续与里程碑交付。
---

Keep project, device and session (`guide access`). Deck owns Deck-managed runs. Verify permission, ownership and current requirements before writes.

Choose one read with `wumode --format compact` and the same route. Use `brief` for a project, `brief --ticket KEY` for a ticket, append `--intent resume` for a read-only recap, or use `next --suggest` only for requested comparisons. Prefer same-session delta with a known baseline. The user chooses work. Never start or take over from a preview.

For a requested backlog item use `ticket create` with {"title":"Review","state":"backlog","object_id":"NEW_UUID","request_id":"NEW_UUID"}. Generate two fresh UUIDs. Check key, parent and state. No auto-claim. Older clients use manage task. Keep payload and key after uncertain delivery.

Read one `wumode guide TOPIC` or guide.md section as needed.

- `guide decisions` for design, planning, execution, requirements, move
- handoff for delta, resume for explicit continuation on the same device, delegation, hooks, milestone
- completion, closure, delivery. Separate implementation, merge, runtime and human acceptance.
- publications, recovery, work

Use `history --recent 6 --ticket KEY` with optional type, since or search. Repeat filters with `--cursor`. Older Hubs require ticket-scoped JSON stdin.
