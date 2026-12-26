# Add a WuMode workflow hint

From a trusted Git checkout run `wumode setup --plan`. Read the managed content and target. Apply that exact preview with `wumode setup --apply PLAN`. Review the Git diff and submit it on a work branch. Existing content outside the marked section stays in place. If the file changed or markers conflict, inspect it before retrying.

For an optional GitHub PR template use `wumode setup --pr-template --plan` and `wumode setup --pr-template --apply PLAN`. Use the repository's existing template if it already has a different location. These commands do not call a model, contact Hub or change GitHub settings. Hints cannot enforce branch protection or ticket association.

Without a CLI, copy the workflow section from the repository's AGENTS.md. Keep the Hub address and access credentials out of tracked files. A user can open the project in Hub, check the board for a related ticket, then supply its key to the agent.
