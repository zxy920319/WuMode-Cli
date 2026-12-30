## Close a milestone child

On Hubs advertising `board.milestone_child`, verify the current handoff and read back `completed` and ticket state after integration. For an eligible general handoff or a previously integrated child still open, use `complete` with `kind=milestone_child`, ticket_id, current row_version, snapshot_id and a fresh request_id. No execution_id or new evidence. Check downstream results first. Preserve any explicit delivery gates. Reconcile lost replies before retrying with the same key. A `closed_unverified` dependency is ordering only and proves no delivery.
