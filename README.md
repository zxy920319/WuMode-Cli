# WuMode Client

**English** · [简体中文](README.zh-CN.md) · [Getting started](#getting-started) · [Website](https://wumode.com/)

**The interface between AI agents and WuMode.**

WuMode Client pairs the `wumode` command-line tool with official Skills. It connects your agent to an authorized project so it can check requirements, read a handoff and report progress without putting credentials in the repository.

Agents can change while the project's working methods stay consistent. Each agent can load the guidance it needs for the current task and leave a record the next agent can use.

## About WuMode

**WuMode is a personal, model-independent AI operating environment.** Your knowledge, decisions, working methods, project history and ability to run tasks should stay with you when you change models, computers or conversations.

### Intelligence beyond the model

**The AI can change while your accumulated intelligence remains.** You can develop an idea with one agent, delegate work to another on your computer, review the result from your phone and save a lesson in Memory. Months later, a different model can pick up the work from the records you share.

| Principle | Meaning |
| --- | --- |
| **Models are replaceable** | Change providers while keeping your work. |
| **Roles persist** | The next agent can see its responsibilities and the criteria for success. |
| **Skills are versioned** | Save, test and refine working methods over time. |
| **Knowledge is shared within authorization** | Agents can reuse experience within the access you grant. |
| **Decisions are auditable** | Trace a decision back to its reasons, evidence and consequences. |
| **Autonomy is earned** | You decide what to delegate based on demonstrated performance. Agents cannot grant themselves more access. |

### Headless operation

WuMode is designed so authorized agents can discover capabilities, read context, act, track progress, recover from interruptions and verify results through supported APIs and command-line tools. Daily work should continue with the browser closed, without simulated clicks. You control access and can revoke it.

## Core capabilities

- **Project discovery.** Match a checkout to a project and inspect the device's current access.
- **Focused guidance.** Load a Skill or one guide topic when a task calls for it.
- **Handoffs.** Read the goal, applicable requirements, earlier results and open decisions.
- **Execution.** Track ownership, report progress and attach evidence to a ticket.
- **Recovery.** Check the outcome of an interrupted request before retrying it.

## Architecture

```mermaid
flowchart LR
    Agent[AI agent] --> Skills[Official Skills]
    Agent --> CLI[wumode CLI]
    Skills -.-> CLI
    CLI --> Hub[WuMode Hub]
    CLI --> Deck[Local Deck]
    CLI <--> Store[Local request records]
```

[Skills](cmd/wumode/skills) describe how to use commands. The Go client selects the project and device, then sends a request to Hub or a supported local Deck operation. The receiving service checks authorization. A project binding identifies the destination and grants no permissions.

For a handoff, the client can retrieve a concise preview or request a fuller context. When a write loses its response, the original request identity helps reconcile the result before another attempt.

## Getting started

Build from the repository root with Go 1.26.8. Use a separate output directory if you already have an installed client.

```powershell
go test ./...
go build -trimpath -o wumode.exe ./cmd/wumode
.\wumode.exe doctor
```

Follow [client login](docs/client-login.md) to connect to Hub. With the intended `wumode` binary on PATH, run these commands **in the project checkout**.

```powershell
wumode projects --access
wumode init --list
wumode init
wumode brief
```

If several projects match, use `wumode init --project-id <UUID>`. Initialization writes the local binding to `.wumode/config.json`. Check the project in the brief before starting work. Keep device credentials, grants, private hostnames and local profiles out of Git.

### Check what changed in the same session

Keep the original handoff in context when comparing changes. Start a new session with a fresh handoff under its own permissions. The [baseline walkthrough](CLI-GUIDE.md#check-what-changed-in-the-same-session) covers saving, comparing and forgetting a local baseline.

## WuMode Ecosystem

![Hub coordinates work across Deck, Client, Memory and Messenger](assets/wumode-ecosystem.svg)

| Component | Role | Responsibility |
| --- | --- | --- |
| [WuMode Hub](https://github.com/zxy920319/WuMode-Hub) | Coordination | Track projects, requirements, decisions and delivery evidence. |
| [WuMode Deck](https://github.com/zxy920319/WuMode-Deck) | Execution | Connect computers, local resources and AI agents. |
| **WuMode Client** | Integration | Give agents a command-line interface and official Skills. |
| WuMode Memory | Knowledge | Preserve knowledge, experience and working methods. |
| [WuMode Messenger](https://github.com/zxy920319/WuMode-Messenger) | Communication | Deliver notifications and synchronize device state. |

---

**Documentation** · [Command guide](CLI-GUIDE.md) · [Protocol](PROTOCOL.md) · [Agent onboarding](docs/agent-onboarding.md) · [Session hooks](docs/session-hooks.md) · [Context recall](docs/context-recall.md) · [Build and integration tests](CLI-GUIDE.md#build-and-test)

First-party work in this version is available under the [MIT + No Capture License 1.1](LICENSE) (`LicenseRef-MITNC-1.1`), a source-available license. Third-party materials retain their own licenses. For earlier versions, see the license shipped with that version.

### Count WuMode output for one reply

Use the first real command to start a count, for example
`wumode --turn new brief --project hub 676 677`. Each command prints a
replacement `--turn ID` and the cumulative footer on stderr. Put that
latest prefix immediately after `wumode` on the next call in this reply.
Keep stdout, exit codes and error handling as usual. Copy only the final
footer line (for example, `WuMode · 本轮提供 3,428 个字符`) to the end of the user-facing reply.
Skip it if any calls went unmeasured. Start fresh for each new request.

For parallel commands, give each the same parent ID. If starting in
parallel, `wumode --turn new` supplies an empty parent. Join the returned
sibling IDs with `+` on the next command or run `wumode --turn ID1+ID2`
to print just the total. Join before branching again. Repeating a receipt
counts it once. Two actual calls count twice, even with identical output.

The CLI counts Unicode code points written to stdout and diagnostic text
on stderr, including whitespace, errors and guides. It excludes the receipt
and footer, shell processing, files read directly by a host (including Skill
entries), and non-WuMode tools. This measures CLI output before host filtering.
It cannot establish what reached the model. Receipts contain counts and
short identifiers, no text. They travel with the command, require no
storage or extra model call, and grant no access. Keep the same session.
Invalid receipts suppress metering without retrying the underlying operation.
Without `--turn` no receipt is emitted.

### Read a bound project

Use `wumode brief 676 677` in the checkout or `wumode brief --project hub 676 677` to select the
verified wumode-hub binding. Results preserve input order, description and acceptance. Exit 7 marks partial or redacted results. Device scopes do not establish ticket eligibility. The local project key is checked against Hub.
After verifying a Hub migration, select the existing authorized device and run
`wumode init --relink --project-id ID --expected-project-id ID --origin URL`
at the checkout root. Both IDs must match the current project. Ordinary reads
never migrate a binding or request new access.
