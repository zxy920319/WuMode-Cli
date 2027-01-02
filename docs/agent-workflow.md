## WuMode project workflow
- Before merging, verify the **Context benchmark** check on the current PR head. A missing or failing result blocks delivery. Investigate increased inputs and lost requirements with the [maintenance procedure](token-baseline.md). Do not refresh a snapshot to clear a failure.
- For questions, use `wumode brief [--project SLUG] NUMBER...` directly. Do not create or claim on session start.
- For execution, review `wumode work [--project SLUG] NUMBER...` and follow authorized actions. Rerun cancelled reads. Reconcile uncertain writes before retrying.
- For changes, check the project's current instructions and match the requested goal to an existing ticket. If Deck manages this run, leave ticket operations and delivery to Deck.
- With an authorized WuMode CLI, keep the same session and project prefix. Only on request use wumode next for candidates, then check the selected ticket's context, ownership and dependencies. Never start the first item by default.
- Without the CLI, open the matching project in WuMode Hub → Board. Reuse an existing ticket or record new work when project rules require it. If access is missing, ask for the project entry, not credentials.
- Keep changes on a work branch and open a PR against the configured target. If a direct push was rejected, keep your commits, push a work branch and link the PR to the correct ticket in Hub. Record any late association truthfully.
