package main

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime/debug"
	"slices"
	"strings"
)

type commandHelp struct {
	Name    string `json:"name"`
	Usage   string `json:"usage"`
	Summary string `json:"summary"`
}

// Only public command names belong here. Hub operations are discovered online.
var commands = []commandHelp{
	{"help", "[command]", "Show local help without a profile"},
	{"commands", "--json", "List CLI entry points, independent of grants"},
	{"guide", "[TOPIC]", "Read one bundled workflow offline or list topics"},
	{"describe", "OPERATION [--schema]", "Read a local contract, not live permissions"},
	{"work", "[--project SLUG] [--full | --present RULES_ID] NUMBER...", "Read before starting. Also: --project UUID work NUMBER... Follow only authorized actions"},
	{"brief", "[--ticket KEY] [--intent overview|idea|implement|debug|review|retro|clarify|resume]", "Read a project or ticket summary without claiming work"},
	{"init", "[--list | --show-binding]", "Inspect projects or bind this checkout"},
	{"setup", "[--pr-template] [--project-id UUID] --plan | --apply DIGEST | --suggest", "Configure checkout workflow hints"},
	{"connect", "URL [BRANCH]", "Request registration with a Hub"},
	{"config", "URL PROJECT [CA]", "Configure a local connection"},
	{"login", "", "Read a credential from protected stdin"},
	{"project", "[create | save-draft]", "Inspect the checkout, create a project or save a confirmed draft delta from JSON (guide clarify)"},
	{"ticket", "create | edit | move | schedule KEY --if-current STAMP", "Schedule only from work with approval. Other writes take JSON. Move changes parent"},
	{"pr", "link", "Associate an existing pull request and check its link"},
	{"calendar", "agenda YYYY-MM-DD [DAYS] [--page N]", "Read 1 to 42 days. Pages require --format compact"},
	{"inbox", "pending", "Read pending decisions"},
	{"prompt-submit", "capabilities | sources | inspect [SOURCE]", "Check local submission support without publishing prompt data"},
	{"waza", "list | get | save", "Read or save a workspace prompt using JSON"},
	{"combo", "list | get | save", "Read or save ordered prompt IDs using JSON"},
	{"assistant", "dispatch | history", "Dispatch development or query ticket history using JSON"},
	{"projects", "[--access-read-only | --access | --diagnostics | --catalog]", "Inspect project routes"},
	{"status", "", "Check the active identity and authorization"},
	{"capabilities", "[--for OP[,OP...]]", "Read live Hub operations and prerequisites"},
	{"sync-access", "", "Pick up pending access for the current device"},
	{"doctor", "[operations | --for OP | repair (--for OP | --all) [--run-id UUID] | status|resume|cancel UUID | history | protect|forget --for cli|hook|workspace.open] [--json]", "List checks with doctor operations. Only repair/resume execute fixes"},
	{"hub", "location | remember | relocate | products | discover | discovery", "Inspect or change the Hub address"},
	{"skill", "list | status [--full] | diff | verify | sync [--check] | install | update [NAME]", "Inspect or synchronize bundled skills"},
	{"overview", "", "Read project information and published requirements"},
	{"next", "[--suggest]", "List candidates or explain a read-only suggestion without claiming work"},
	{"history", "[--recent N] [--ticket KEY] [--type KIND] [--since RFC3339] [--search TEXT] [--cursor TOKEN] [--expand]", "Query a bounded event page. Use JSON stdin for document and ticket history"},
	{"owner", "URL messages|maintenance|storage|decision ACTION [--tailnet]", "Use an isolated interactive owner session. Send JSON via stdin"},
	{"deck", "status | capabilities | agent status|select | workspace [trees|sessions|hub] | usage | update status|check | task ACTION | cleanup ACTION | storage ACTION | resources ACTION", "Use a verified local Deck. See guide local-deck for inputs"},
	{"context", "", "Read a ticket by ticket_key or ticket_id on stdin"},
	{"compile-context", "", "Compile work requirements or a handoff from JSON on stdin"},
	{"context-baseline", "save | forget", "Manage an explicitly viewed local baseline"},
	{"requirements", "TICKET_UUID", "Inspect requirement changes"},
	{"manage", "", "Run a Hub operation by JSON kind on stdin"},
	{"business", "OPERATION", "Run a business operation with JSON input"},
	{"automation", "ACTION | admin KIND", "Discover or run automation"},
	{"review", "get | create | revise | corrections", "Read or update retrospective reports"},
	{"memory", "COMMAND", "Use project Memory with an explicit project. Run memory sources to check rule origins without private text"},
	{"vault", "COMMAND", "Use Vault with an explicit project"},
	{"files", "[get KEY NAME --out PATH]", "Save a linked attachment locally, or use JSON on stdin"},
	{"idea-draft", "", "Prepare an idea draft"},
	{"prepare", "KEY", "Prepare a general ticket from JSON on stdin"},
	{"start", "[KEY [--review STAMP] | --new TITLE]", "Start a ticket or create a draft; bare start reads JSON"},
	{"take", "KEY --from EXECUTION --confirm", "Continue eligible work"},
	{"note", "KEY TEXT", "Report progress"},
	{"done", "KEY [--check] [--pr NUMBER|URL]", "Check or submit completion"},
	{"claim", "", "Low-level JSON. For normal execution use work NUMBER then the returned start command"},
	{"report", "", "Record progress from JSON"},
	{"block", "", "Record a blocker"},
	{"resume", "", "Resume an authorized execution"},
	{"ack", "", "Acknowledge reviewed requirements"},
	{"handoff", "", "Hand off an execution"},
	{"retarget", "", "Change the execution target"},
	{"evidence", "", "Read ticket evidence"},
	{"complete", "", "Submit completion or milestone evidence"},
	{"approve-delivery", "", "Record an authorized release decision"},
	{"execution", "[UUID]", "Inspect recorded executions"},
	{"sync", "[--confirm]", "Reconcile queued writes, including completion only with confirmation"},
	{"activity", "COMMAND", "Manage optional activity reporting"},
	{"hook", "COMMAND", "Run a session hook"},
	{"ticket-hook", "ACTION KEY", "Run a ticket workflow hook"},
	{"desktop", "ACTION PROJECT EXECUTION", "Use a separately bound desktop delegation"},
	{"desktop-dispatch", "", "Dispatch a desktop request"},
	{"desktop-status", "", "Check desktop delegation status"},
	{"desktop-cancel", "", "Request cancellation of a desktop delegation"},
	{"dsh", "PROJECT COMMAND", "Use an independent DSH session"},
	{"resume-ticket", "REFERENCE", "Open a ticket handoff"},
	{"resume-link", "REFERENCE", "Resolve a handoff link"},
	{"open-uri", "URI", "Handle a local handoff URL"},
	{"register-uri", "", "Register the local handoff handler"},
}

func clientVersion() string {
	version, rev, dirty := "devel", "", ""
	if b, ok := debug.ReadBuildInfo(); ok {
		if b.Main.Version != "" && b.Main.Version != "(devel)" {
			version = b.Main.Version
		}
		for _, s := range b.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = " " + s.Value
			case "vcs.modified":
				if s.Value == "true" {
					dirty = " (modified)"
				}
			}
		}
	}
	return "wumode " + version + rev + dirty
}

func offlineHelp(args []string, out io.Writer) (bool, error) {
	_, rest, err := takeSessionFlag(args)
	if err != nil {
		return false, nil // Preserve command-specific validation.
	}
	a := packArgs(rest)
	if len(a) == 0 {
		return false, nil
	}
	write := func(text string) (bool, error) { _, err := fmt.Fprintln(out, text); return true, err }
	if slices.Equal(a, []string{"--version"}) {
		return write(clientVersion())
	}
	if len(a) == 2 && a[1] == "--help" {
		a = []string{"help", a[0]}
	}
	if a[0] == "describe" {
		return true, describeOperation(a[1:], out)
	}
	if a[0] == "guide" {
		return true, guideCommand(a[1:], out)
	}
	if a[0] == "commands" {
		if !slices.Equal(a, []string{"commands", "--json"}) {
			return true, fmt.Errorf("usage: wumode commands --json")
		}
		return true, json.NewEncoder(out).Encode(commands)
	}
	if a[0] != "help" && a[0] != "--help" && a[0] != "-h" {
		if !strings.HasPrefix(a[0], "-") && !slices.ContainsFunc(commands, func(c commandHelp) bool { return c.Name == a[0] }) {
			return true, fmt.Errorf("unknown command; run wumode --help")
		}
		return false, nil
	}
	if len(a) == 1 {
		var names []string
		for _, c := range commands {
			names = append(names, c.Name)
		}
		return write("wumode [--turn new|ID] [--format json|compact|human|debug] [--device UUID] [--project UUID] COMMAND\nLocal: --version | help COMMAND | commands --json | describe OPERATION [--schema]\nHub permissions: capabilities --for OP[,OP...]\nViews: status, overview, next, capabilities, context, compile-context, brief, calendar, inbox\nRecovery: --errors json [route] COMMAND\n" + strings.Join(names, " "))
	}
	if len(a) == 2 {
		if a[1] == "compile-context" {
			_, err := io.WriteString(out, compileContextHelp)
			return true, err
		}
		for _, c := range commands {
			if c.Name == a[1] {
				return write(strings.TrimSpace("wumode "+c.Name+" "+c.Usage) + "\n" + c.Summary)
			}
		}
	}
	return true, fmt.Errorf("unknown help topic; run wumode --help")
}
