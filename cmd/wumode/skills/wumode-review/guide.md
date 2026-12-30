<!-- topic review -->
Link the original board, outcome, expected evidence and observed gaps.
Distinguish a failed method from a missing permission. Compare viable alternatives
without reopening historical tickets. Zero proposals is valid. Keep suggestions
separate from owner decisions, implementation and verified effect. Record approved
actions through normal task planning only when authorized. Check actual client
support before promising a review command. Report missing capability and preserve
the review in the requested channel. For recurring corrections across selected reports see `wumode guide corrections`.

<!-- topic evidence -->
## Headless report and evidence

Use the authorized project and session prefix. Read capabilities for
workspace.retro_get and workspace.retro. If unsupported, use existing
business workspace.retro_list for authorized reads only. Never infer a ticket
from a legacy title. Do not send a write to compensate for a failed read.

* Pipe {"input":{"TicketID":"<original UUID>"}} to review get. Alternatively
  use ID (report UUID) and optional Revision. Check history, then inspect
  each relevant revision. report.runs contains execution, snapshot, result,
  merges and evidence as recorded then. Missing evidence is unknown.
* For a new authorized report pipe {"request_id":"<stable UUID>","input":
  {"ID":"<report UUID>","TicketID":"<original UUID>","Title":"...","Body":"...",
  "RetroKind":"comparison","Version":0}} to review create. Use success,
  failure or comparison. For review revise retain both IDs, supply the
  latest Version and full content with a new request_id. Both commands
  verify the saved revision. On interruption read that exact revision.
  Reuse the unchanged original request only for a retry. On conflict compare
  the latest report before editing. On denial stop.
* records follows each candidate at that revision by ID and version through
  the owner decision, action, implementation and independent effect. An empty
  array is valid. For authorized proposals only use business workspace.record
  with Kind candidate and Note <report UUID>@<revision>. Never auto-file actions.
