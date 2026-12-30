# Add a WuMode workflow hint

From a trusted Git checkout run `wumode setup --plan`. Read the managed content and target. Apply that exact preview with `wumode setup --apply PLAN`. Review the Git diff and submit it on a work branch. Existing content outside the marked section stays in place. If the file changed or markers conflict, inspect it before retrying.

For a bound checkout use `wumode setup --project-id UUID --plan` and keep that prefix for `--apply PLAN`. For the Hub product checkout, the current `wumode-hub` slug requires a matching origin or explicit local ID. Only current `.wumode` configuration supplies identity. Leftover retired files cannot select a project or cause duplicate entries. An unrelated remote, conflicting IDs or an unresolved alias stops setup. Verify the binding before retrying. Generic unbound checkouts can preview a neutral hint without identifying a project.

Read `diff.action`, the starting line, baseline and block hashes. `append` adds a new section. `replace` requires the generated section to match its digest and Git HEAD. `preserve` keeps a project-maintained section verified against Git HEAD. `unchanged` needs no commit. Generated entries record a template version and digest. A local checksum alone cannot authorize replacement. For unknown or edited blocks, inspect the reported lines, compare against the original in Git and resolve manually on a branch. Keep a single pair of markers. Preview again after any changes.

Only submit a PR for a reviewed entry change or authorized offline instructions. Ordinary Hub publications require no file changes. Local setup cannot verify current remote policy. Without Hub access, use the repository README and contribution guide for independent build and test work. Verify current access and versions online before restricted actions.

The separate `setup preview ROOT` and `setup apply ROOT` scaffolding commands use generic placeholders. They do not export project descriptions or charter titles. Existing documents remain untouched.

For an optional GitHub PR template use `wumode setup --pr-template --plan` and `wumode setup --pr-template --apply PLAN`. Use the repository's existing template if it already has a different location. These commands do not call a model, contact Hub or change GitHub settings. Hints cannot enforce branch protection or ticket association.

Without a CLI, copy the workflow section from the repository's AGENTS.md. Keep the Hub address and access credentials out of tracked files. A user can open the project in Hub, check the board for a related ticket, then supply its key to the agent.
