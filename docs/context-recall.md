# Read linked Ideas and Memory in a context preview

Use an existing project UUID, ticket and session. Start with a synthetic
ticket key and no other fields. Keep the same device flag as the current
project registration.

```powershell
$preview = '{"ticket_key":"OLD-17"}' | wumode --project $project compile-context | ConvertFrom-Json
$preview.payload
$preview.missing
```

The default compact preview includes available reported progress and
filtered completion records. Check the recorded sequence for resolving
blockers. For a closed ticket, follow the cited receipt to inspect individual
repository results or a parent's closure record. Self-reports, past results
and merges cannot establish current deployment. For details, read the
original ticket and evidence under the same authorization.

Supply topics for a focused lookup. Only request ordinary shared results
when authorized and wanted.

```powershell
$view = '{"ticket_key":"OLD-17","topics":["Waza","Harness"],"include_shared":true}' | wumode --project $project compile-context | ConvertFrom-Json
$view.missing
$view.conflicts
$view.sources
```

The preview keeps Hub requirements separate from optional material. Nothing
is saved to Ideas, Git or Memory. A pointer skips these reads. Set
`"memory":"off"` to skip Memory. The default `optional` retains the ticket
when Memory is unavailable. Use `required` for a hard dependency.
A query with no matching evidence yields `no_hits`. A missing resource,
authorization failure, rate or budget limit, offline service and lagging
index have separate reasons. A repeated version or snapshot change stops
the compile after one retry. Check these gaps before acting.

## Linked Ideas

The reader follows the ticket's `idea_background.next_offset` with the
original ticket UUID and snapshot. It validates offsets and checks the pages
again before releasing the result. It reads at most eight distinct pages
and makes at most four targeted detail calls. A continuation gap names the
next context offset or the `idea_get` or `idea_version` read to use with the
cited ID. Use the same device, project and permissions.

The reader compares current content with the linked version for a changed
Idea. It only renders original wording that remains visible and distinguishes
suggestions, disagreements, corrections and withdrawals. Archived records
are references only. Use the topic `原话` for explicitly shared user excerpts.
This reserves two calls to verify the evidence is still current. Missing or
unverified excerpts remain unknown. The reader never opens private sessions.

## Retrieval policy

The current device must have independent Memory access for this project,
origin and trust roots. The reader checks authorization before and after the
read, obtains the active branch tip through Memory work capabilities and
checks the project with spaces. For ordinary retrieval, every search and
expansion uses the same scope. The required charter has a narrower path.

| Request | Project-required charter | Ordinary shared material |
|---|---|---|
| Omit `include_shared` | Check the applicable publication and authorized charter | Excluded |
| `"include_shared":false` | Excluded | Excluded |
| `"include_shared":true` | Check the applicable publication and authorized charter | Only within current access |
| `"memory":"off"` | No Memory read | No Memory read |

If a required policy cannot be checked, report the gap. A preview is still
useful for diagnosis. Do not retry with a wider scope. The charter reader checks
the Hub publication digest and the Memory charter document against the
same verified main tip and active snapshot.

After a local Git cutover the live tip comes from Hub. A pre-cutover site
can provision a **trusted authoritative bare Memory repository** through
`WUMODE_MEMORY_BARE_<project UUID without hyphens>`. Only a local absolute
path is accepted. Its `refs/heads/main` must be authoritative. Do not point
it at a clone, a project checkout or a user-supplied path. With no trusted
tip, dependent reads are unavailable. The CLI never runs Git or follows
links from retrieved material.

The planner uses up to four distinct short queries, each with a limit of
eight. Explicit document IDs take priority, followed by supplied topics,
ticket tags, tool names and purpose. Ordinary tickets without any such
terms need no guessed topic. For a charter-only read, use the authorized
snapshot from spaces. On older preview services that omit this snapshot,
a charter ID search can locate the snapshot. Its hits are never expanded.
Results from different queries are combined using reciprocal rank fusion
with a constant of 60. Ties use document ID, first line and chunk ID.
At most two chunks per document and twelve optional chunks in total are
expanded. References retain the commit, chunk and line range. Matching
content from the same authorized scope and version retains each citation.
Only explicit relations flag conflicting or corrected records. A change
reference expands one line. The compiler never fetches an entire changelog.

## Reproduction and compatibility

Run `go test ./cmd/wumode -run Pack -count=1 -v`, `go test ./...` and
`go vet ./...`. The Windows profile tests need temporary hard-link support.
`TestPackRecallTwenty` freezes five groups of four synthetic tasks and tests
the production planner, ranker, reader and compiler against a small
case-insensitive lexical fixture. The sample has 23 labeled references in
18 tasks plus one denied and one empty result. On Windows the initial run
retrieved all 23 within the first eight results. This fixture gives no
reason by itself to schedule MI-F01. Reassess misses on representative
authorized data. This run measures neither production PostgreSQL ranking
nor blind handoff quality.

The optional basis fields are `idea_versions`, `memory_snapshot` and
`memory_commit`. There is no storage migration. Older clients can continue
to use `context`. To roll back the reader, restore the previous CLI build.
The existing Memory subcommands and authorization profiles are unchanged.
