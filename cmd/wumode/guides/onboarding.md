## Optional checkout setup

For a question confirm project identity and use `brief --intent overview` (older clients can use `overview`). Only for requested changes inspect `next` candidates and verify ownership, requirements and dependencies. Recheck current published versions before writes. If unavailable, check the project in Hub or identify what remains unverified.

Preview `wumode setup --plan` for an unbound checkout. For a known binding use `wumode setup --project-id UUID --plan`. Verify the project and managed text. Replace `--plan` with `--apply DIGEST` to apply the reviewed change. Resolve conflicts and repeat preview after any edits or binding changes.

Optional `wumode setup --suggest` checks a fixed set of root documentation and test files locally. Review sources before copying any suggestion to a Hub draft. No automatic transfer or publication.
