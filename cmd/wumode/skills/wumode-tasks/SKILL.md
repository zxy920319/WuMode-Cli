---
name: wumode-tasks
description: WuMode 工单、待办、接续与里程碑交付。
---

Keep project, device and session. If unsure use `wumode guide access`. Check permissions and requirements. Questions are read-only (`brief --ticket KEY`). Verify context before writes. Deck handles tickets and delivery for Deck-managed runs.

For a simple requested backlog item use `ticket create` with {"title":"Review","state":"backlog","object_id":"NEW_UUID","request_id":"NEW_UUID"}. Generate two fresh UUIDs. Verify the returned key, parent and state. No automatic claim. On older clients use manage task. Keep the original payload and key after uncertain delivery.

Read one `wumode guide TOPIC` or guide.md section. For design choices use `guide decisions`.

- Use planning for Goal and acceptance, execution for prepare, claim and start, requirements for changed scope, and move for parent changes.
- Use handoff for preview, full or same-session delta. Use resume for takeover. Verify the exact continuable execution and same device. Reconcile before continuing.
- Use delegation for Assistant context modes, hooks for authorized ticket hooks and milestone for grouped work.
- Use completion for evidence, closure for status-only decisions and delivery for PR and release checks. Keep implementation, merge, runtime and human acceptance distinct.
- Use publications for long sources, recovery for failures and work for authorized lessons.

For one history page use `history --recent 6 --ticket KEY`, optionally with `--type`, `--since` or `--search`. Repeat the filters with `--cursor`. On an old Hub use ticket-scoped JSON stdin only.
