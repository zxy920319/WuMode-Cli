package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

var ticketKeyPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{1,15}-[0-9]+$`)
var pullPattern = regexp.MustCompile(`(?i)(?:/pull/|pull/)(\d+)$|^(\d+)$`)

type ticketView struct {
	remote.Response
	Requirements ticketRequirements
}

type ticketRequirements struct {
	Inherited string `json:"inherited_target"`
	Ready     bool   `json:"ready"`
	Leaf      *bool  `json:"leaf"`
	Ticket    struct {
		Title      string   `json:"title"`
		Type       string   `json:"type"`
		Prepared   bool     `json:"prepared"`
		Tags       []string `json:"tags"`
		WorkBranch string   `json:"work_branch"`
		Target     string   `json:"target_branch"`
		Gate       string   `json:"completion_gate"`
		Definition struct {
			Goal       string `json:"goal"`
			GoalSource string `json:"goal_source"`
			Acceptance []struct {
				ID       string `json:"id"`
				Required bool   `json:"required"`
				Text     string `json:"text"`
			} `json:"acceptance"`
		} `json:"definition"`
	} `json:"ticket"`
	Repository struct {
		CanonicalURL string `json:"canonical_url"`
		Branch       string `json:"integration_branch"`
	} `json:"repository"`
}

type lifecycleFlags struct {
	Key      string
	Review   string
	Title    string
	From     uuid.UUID
	Confirm  bool
	Check    bool
	Summary  string
	Evidence map[string]string
	PR       int64
	PullURL  string
	Head     string
	Result   string
	Note     string
}

func lifecycleCommand(p profile, dir, native string, args []string, stdin io.Reader, stdout io.Writer) error {
	if args[0] == "prepare" {
		return prepareTicket(p, args, stdin, stdout)
	}
	flags, err := parseLifecycle(args)
	if err != nil {
		return err
	}
	switch args[0] {
	case "start":
		return startTicket(p, dir, native, flags, stdout)
	case "take":
		return takeTicket(p, dir, native, flags, stdout)
	case "note":
		return noteTicket(p, dir, native, flags, stdout)
	case "done":
		return doneTicket(p, dir, native, flags, stdout)
	default:
		return invalid
	}
}

func parseLifecycle(args []string) (lifecycleFlags, error) {
	var flags lifecycleFlags
	flags.Evidence = map[string]string{}
	if len(args) < 2 {
		return flags, invalid
	}
	rest := args[1:]
	if args[0] == "start" && rest[0] == "--new" {
		if len(rest) != 2 || strings.TrimSpace(rest[1]) == "" {
			return flags, invalid
		}
		flags.Title = strings.TrimSpace(rest[1])
		return flags, nil
	}
	if !ticketKeyPattern.MatchString(rest[0]) {
		return flags, fmt.Errorf("%w: ticket key must match exactly, for example WI-123", invalid)
	}
	flags.Key = strings.ToUpper(rest[0])
	rest = rest[1:]
	if args[0] == "note" {
		if len(rest) == 0 {
			return flags, invalid
		}
		flags.Note = strings.TrimSpace(strings.Join(rest, " "))
		if flags.Note == "" {
			return flags, invalid
		}
		return flags, nil
	}
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--review":
			if args[0] != "start" || flags.Review != "" || i+1 >= len(rest) || len(rest[i+1]) != 24 {
				return flags, invalid
			}
			i++
			flags.Review = rest[i]
		case "--confirm":
			flags.Confirm = true
		case "--check":
			if args[0] != "done" {
				return flags, invalid
			}
			flags.Check = true
		case "--from", "--summary", "--pr", "--head", "--result", "--evidence":
			if i+1 >= len(rest) {
				return flags, invalid
			}
			value := rest[i+1]
			i++
			switch rest[i-1] {
			case "--from":
				id, err := uuid.Parse(value)
				if err != nil || id == uuid.Nil || id.String() != value {
					return flags, invalid
				}
				flags.From = id
			case "--summary":
				flags.Summary = value
			case "--pr":
				n, err := parsePull(value)
				if err != nil {
					return flags, err
				}
				if flags.PR != 0 {
					return flags, invalid
				}
				flags.PR = n
				if strings.Contains(value, "/") {
					flags.PullURL = strings.TrimSpace(value)
				}
			case "--head":
				flags.Head = value
			case "--result":
				flags.Result = value
			case "--evidence":
				key, val, ok := strings.Cut(value, "=")
				if !ok || strings.TrimSpace(key) == "" {
					return flags, invalid
				}
				flags.Evidence[strings.TrimSpace(key)] = val
			}
		default:
			return flags, invalid
		}
	}
	if flags.Review != "" && flags.Confirm {
		return flags, invalid
	}
	if args[0] == "take" && flags.From != uuid.Nil && !flags.Confirm {
		return flags, fmt.Errorf("take requires --confirm with --from")
	}
	return flags, nil
}

func parsePull(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	m := pullPattern.FindStringSubmatch(raw)
	if m == nil {
		return 0, fmt.Errorf("pull request must be a number or GitHub pull URL")
	}
	n := m[1]
	if n == "" {
		n = m[2]
	}
	v, err := strconv.ParseInt(n, 10, 64)
	if err != nil || v <= 0 {
		return 0, invalid
	}
	return v, nil
}

func readTicket(p profile, key string) (ticketView, error) {
	out, err := p.call("context", remote.Request{TicketKey: key})
	if err != nil {
		return ticketView{}, err
	}
	view := ticketView{Response: out}
	if out.TicketKey != key || out.Ticket == nil || *out.Ticket == uuid.Nil || json.Unmarshal(out.Context, &view.Requirements) != nil {
		return ticketView{}, invalid
	}
	return view, nil
}

func sessionCommand(native, command string) string {
	id := currentIdentity(native)
	if id.Agent == "cursor" {
		if raw, ok := safeHookSession(id.Raw); ok {
			return prefixHookCommand(command, hookSessionPrefix(id.Agent, raw))
		}
	}
	return command
}

func startTicket(p profile, dir, native string, flags lifecycleFlags, stdout io.Writer) error {
	if flags.Title != "" {
		created, err := createTicket(p, flags.Title)
		if err != nil {
			if connectionFailed(err) {
				return fmt.Errorf("start must be online")
			}
			return err
		}
		view, err := readTicket(p, created)
		if err != nil {
			return fmt.Errorf("created %s but could not read it: %w", created, err)
		}
		if view.Requirements.Ticket.Prepared {
			flags.Key = created
		} else {
			return json.NewEncoder(stdout).Encode(lifecycleResult("created", view, map[string]any{
				"ready": false,
				"next":  sessionCommand(native, "load ticket-rubric and run wumode prepare "+created),
			}))
		}
	}
	view, err := readTicket(p, flags.Key)
	if err != nil {
		if connectionFailed(err) {
			return fmt.Errorf("start must be online")
		}
		return err
	}
	if flags.Review != "" && flags.Review != reviewStamp(view.Response) {
		return errReviewExpired
	}
	if view.State == "done" {
		return fmt.Errorf("%s is already done", flags.Key)
	}
	if view.Requirements.Leaf == nil || !*view.Requirements.Leaf {
		return fmt.Errorf("%s: select an executable leaf ticket", flags.Key)
	}
	if !view.Requirements.Ticket.Prepared {
		if view.Requirements.Ticket.Type != "general" {
			return fmt.Errorf("%s requires a project code-ticket plan", flags.Key)
		}
		_ = json.NewEncoder(stdout).Encode(lifecycleResult("needs_refinement", view, map[string]any{
			"ready": false,
			"next":  sessionCommand(native, "load ticket-rubric and run wumode prepare "+flags.Key),
		}))
		return fmt.Errorf("%s is not ready; Next step: load ticket-rubric and run %s", flags.Key, sessionCommand(native, "wumode prepare "+flags.Key))
	}
	if view.Assigned && view.Execution != nil {
		if err := resumeChecked(dir, native, p, view); err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(lifecycleResult("resumed", view, nil))
	}
	if view.Continuable != nil {
		return fmt.Errorf("%s is running in another session; only after authorization use %s", flags.Key, sessionCommand(native, fmt.Sprintf("wumode take %s --from %s --confirm", flags.Key, view.Continuable)))
	}
	if (view.State == "in_progress" || view.State == "blocked") && !view.Assigned {
		return fmt.Errorf("%s is assigned elsewhere; return to its original session or wait for handoff", flags.Key)
	}
	if !view.Requirements.Ready || view.State != "todo" {
		return fmt.Errorf("%s is not ready; check dependencies and state in Hub before starting", flags.Key)
	}
	workspace, err := workspaceReport(p, view)
	if err != nil {
		return err
	}
	if !view.Assigned {
		view, err = writeTicket(p, dir, native, "claim", view, remote.Request{}, flags.Confirm)
		if err != nil {
			return err
		}
	}
	view, err = writeTicket(p, dir, native, "start", view, remote.Request{Workspace: workspace}, flags.Confirm)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(lifecycleResult("started", view, nil))
}

func takeTicket(p profile, dir, native string, flags lifecycleFlags, stdout io.Writer) error {
	view, err := readTicket(p, flags.Key)
	if err != nil {
		if connectionFailed(err) {
			return fmt.Errorf("take must be online")
		}
		return err
	}
	if view.Assigned && view.Execution != nil {
		if err := resumeChecked(dir, native, p, view); err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(lifecycleResult("resumed", view, nil))
	}
	if view.Continuable == nil {
		if (view.State == "in_progress" || view.State == "blocked") && !view.Assigned {
			return fmt.Errorf("%s is assigned elsewhere and cannot be continued here; check context and history", flags.Key)
		}
		return fmt.Errorf("%s has no continuable execution", flags.Key)
	}
	preview := takePreview(dir, view)
	if flags.From == uuid.Nil || !flags.Confirm {
		_ = json.NewEncoder(stdout).Encode(preview)
		return fmt.Errorf("take %s requires --from %s --confirm", flags.Key, view.Continuable)
	}
	if flags.From != *view.Continuable {
		return fmt.Errorf("take --from does not match continuable_execution_id")
	}
	kind := "continue_active"
	if view.State == "blocked" {
		kind = "continue_blocked"
	}
	summary := flags.Summary
	if summary == "" {
		summary = "continue " + flags.Key + " from " + flags.From.String()
	}
	workspace, err := workspaceReport(p, view)
	if err != nil {
		return err
	}
	view, err = writeTicket(p, dir, native, "start", view, remote.Request{
		Kind: kind, Execution: flags.From, Summary: summary, Workspace: workspace,
	}, true)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(lifecycleResult("taken", view, preview))
}

func noteTicket(p profile, dir, native string, flags lifecycleFlags, stdout io.Writer) error {
	view, err := readTicket(p, flags.Key)
	if err != nil {
		if !connectionFailed(err) {
			return err
		}
		state, ok := localTicket(dir, native, flags.Key, p.Project)
		if !ok {
			return fmt.Errorf("hub unreachable and %s has no local execution", flags.Key)
		}
		view = offlineView(state)
	}
	if !view.Assigned || view.Execution == nil {
		return fmt.Errorf("%s has no execution in this session", flags.Key)
	}
	view, err = writeTicket(p, dir, native, "report", view, remote.Request{Execution: *view.Execution, Summary: flags.Note}, flags.Confirm)
	if err != nil {
		return err
	}
	if view.State == queuePending || view.State == queueUnknown {
		return json.NewEncoder(stdout).Encode(map[string]any{"action": "queued", "ticket_key": flags.Key, "status": view.State, "execution_id": view.Execution})
	}
	return json.NewEncoder(stdout).Encode(lifecycleResult("noted", view, nil))
}

func doneTicket(p profile, dir, native string, flags lifecycleFlags, stdout io.Writer) error {
	view, err := readTicket(p, flags.Key)
	if err != nil {
		if flags.Check || !connectionFailed(err) {
			return err
		}
		state, ok := localTicket(dir, native, flags.Key, p.Project)
		if !ok {
			return fmt.Errorf("hub unreachable and %s has no local execution", flags.Key)
		}
		view = offlineView(state)
	}
	if flags.Check || view.State != "done" && view.Assigned && view.Execution != nil {
		if err := mergeFields(view, &flags, githubPull); err != nil {
			return err
		}
	}
	missing := missingCompletion(view, flags)
	if flags.Check {
		return json.NewEncoder(stdout).Encode(map[string]any{
			"ticket_key": flags.Key,
			"state":      view.State,
			"check":      true,
			"missing":    missing,
		})
	}
	if view.State == "done" {
		return json.NewEncoder(stdout).Encode(lifecycleResult("done", view, nil))
	}
	if !view.Assigned || view.Execution == nil {
		return fmt.Errorf("%s has no execution in this session", flags.Key)
	}
	if len(missing) > 0 {
		_ = json.NewEncoder(stdout).Encode(map[string]any{"ticket_key": flags.Key, "missing": missing})
		return fmt.Errorf("done %s is missing required evidence", flags.Key)
	}
	in := remote.Request{Execution: *view.Execution, Summary: flags.Summary, Evidence: flags.Evidence}
	if in.Summary == "" {
		in.Summary = "complete " + flags.Key
	}
	if flags.PR > 0 {
		in.Merges = []remote.Merge{{PR: flags.PR, Head: flags.Head, Result: flags.Result, Contribution: in.Summary}}
	}
	view, err = writeTicket(p, dir, native, "complete", view, in, flags.Confirm)
	if err != nil {
		return err
	}
	if view.State == queuePending || view.State == queueUnknown {
		return json.NewEncoder(stdout).Encode(map[string]any{"action": "queued", "ticket_key": flags.Key, "status": view.State, "execution_id": view.Execution, "confirm_required": true})
	}
	return json.NewEncoder(stdout).Encode(lifecycleResult("done", view, nil))
}

func createTicket(p profile, title string) (string, error) {
	id := uuid.New()
	task, _ := json.Marshal(map[string]any{"Title": title, "Tags": []string{}})
	out, err := p.call("manage", remote.Request{Kind: "task", Object: id, Key: uuid.New(), Task: task})
	if err != nil {
		return "", err
	}
	if out.TicketKey == "" {
		return "", fmt.Errorf("created ticket %s has no key yet", id)
	}
	return out.TicketKey, nil
}

type ticketPlanInput struct {
	Description string   `json:"description"`
	Criteria    []string `json:"criteria"`
	Scope       []string `json:"scope,omitempty"`
	OutOfScope  []string `json:"out_of_scope,omitempty"`
}

func cleanPlanLines(values []string, limit int) ([]string, error) {
	if len(values) > limit {
		return nil, invalid
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || strings.ContainsRune(value, 0) || len(value) > 2048 {
			return nil, invalid
		}
		out = append(out, value)
	}
	return out, nil
}

// prepareTicket records a ticket-rubric-approved minimal plan before start.
// It never invents criteria or changes assignment; the caller supplies the
// reviewed text on stdin as JSON.
func prepareTicket(p profile, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) != 2 || !ticketKeyPattern.MatchString(args[1]) {
		return invalid
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 64<<10+1))
	if err != nil || len(raw) > 64<<10 {
		return invalid
	}
	var input ticketPlanInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		return invalid
	}
	input.Description = strings.TrimSpace(input.Description)
	if input.Description == "" || len(input.Description) > 8192 {
		return invalid
	}
	criteria, err := cleanPlanLines(input.Criteria, 100)
	if err != nil || len(criteria) == 0 {
		return invalid
	}
	scope, err := cleanPlanLines(input.Scope, 50)
	if err != nil {
		return invalid
	}
	outOfScope, err := cleanPlanLines(input.OutOfScope, 50)
	if err != nil {
		return invalid
	}

	key := strings.ToUpper(args[1])
	view, err := readTicket(p, key)
	if err != nil {
		return err
	}
	if view.State != "todo" && view.State != "backlog" {
		return fmt.Errorf("%s is %s; only an unstarted ticket can be prepared", key, view.State)
	}
	if view.Ticket == nil {
		return invalid
	}
	if view.Requirements.Ticket.Type != "general" {
		return fmt.Errorf("wumode prepare currently supports general tickets; use the project's code-ticket plan flow for %s", key)
	}
	if !view.Requirements.Ticket.Prepared {
		tags := view.Requirements.Ticket.Tags
		if tags == nil {
			tags = []string{}
		}
		task, err := json.Marshal(map[string]any{
			"Title":       view.Requirements.Ticket.Title,
			"Description": input.Description,
			"Tags":        tags,
			"Plan": map[string]any{
				"Type":       "general",
				"Prepared":   true,
				"Scope":      scope,
				"OutOfScope": outOfScope,
				"Criteria":   criteria,
			},
		})
		if err != nil {
			return err
		}
		if _, err = p.call("manage", remote.Request{
			Kind: "task", Object: *view.Ticket, Key: uuid.New(), Version: view.Version, Task: task,
		}); err != nil {
			return err
		}
	}
	fresh, err := readTicket(p, key)
	if err != nil {
		return err
	}
	next := ""
	if fresh.Requirements.Ready && fresh.Requirements.Leaf != nil && *fresh.Requirements.Leaf {
		next = sessionCommand(p.Native, "wumode start "+key)
	}
	if err := json.NewEncoder(stdout).Encode(map[string]any{
		"ticket_key":  key,
		"state":       fresh.State,
		"row_version": fresh.Version,
		"ready":       fresh.Requirements.Ready,
		"next":        next,
	}); err != nil {
		return err
	}
	if !fresh.Requirements.Ready {
		return fmt.Errorf("%s was prepared but is not ready; rerun ticket-rubric and reconcile dependencies before start", key)
	}
	return nil
}

func writeTicket(p profile, dir, native, action string, view ticketView, in remote.Request, confirm bool) (ticketView, error) {
	if (action == "report" || action == "complete") && view.Execution != nil {
		for _, queued := range loadQueue(dir) {
			if queued.Status != queueSynced && queued.Project == p.Project && queued.Native == native && queued.Execution == *view.Execution && queued.Action == action && (action == "complete" || queued.Payload.Summary == in.Summary) {
				return ticketView{}, fmt.Errorf("%s already queued; reconcile with sync before repeating", action)
			}
		}
	}
	fresh, err := refreshForWrite(p, view, confirm)
	if err == nil && action == "start" && in.Execution != uuid.Nil && (fresh.Continuable == nil || *fresh.Continuable != in.Execution || fresh.State != view.State) {
		return ticketView{}, fmt.Errorf("continuation changed; read context and history again before continuing")
	}
	if err != nil {
		if connectionFailed(err) && (action == "report" || action == "complete") {
			item, qerr := enqueueWrite(dir, native, p, action, view, in)
			if qerr != nil {
				return ticketView{}, qerr
			}
			view.State = item.Status
			return view, nil
		}
		if connectionFailed(err) {
			return ticketView{}, fmt.Errorf("%s must be online", action)
		}
		return ticketView{}, err
	}
	if fresh.Ticket == nil || fresh.Snapshot == nil {
		return ticketView{}, invalid
	}
	in.Ticket = *fresh.Ticket
	in.Version = fresh.Version
	in.Snapshot = *fresh.Snapshot
	in.Key = uuid.New()
	out, err := p.call(action, in)
	if err != nil {
		if connectionFailed(err) && (action == "report" || action == "complete") {
			item, qerr := enqueueWrite(dir, native, p, action, fresh, in)
			if qerr != nil {
				return ticketView{}, qerr
			}
			fresh.State = item.Status
			return fresh, nil
		}
		if connectionFailed(err) {
			return ticketView{}, fmt.Errorf("%s must be online", action)
		}
		if err.Error() == "Core returned HTTP 409" || action == "complete" && err.Error() == "Core returned HTTP 400" {
			reread, readErr := readTicket(p, fresh.TicketKey)
			if readErr != nil {
				return ticketView{}, fmt.Errorf("%w: context refresh failed (%v); no retry submitted", err, readErr)
			}
			return ticketView{}, fmt.Errorf("%w: refreshed %s version %d; compare current requirements and assignment before retrying", err, reread.State, reread.Version)
		}
		return ticketView{}, err
	}
	if out.TicketKey == "" {
		out.TicketKey = fresh.TicketKey
	}
	if out.Ticket == nil {
		out.Ticket = fresh.Ticket
	}
	next, readErr := readTicket(p, fresh.TicketKey)
	if readErr != nil {
		if action == "report" || action == "complete" {
			item, qerr := enqueueWrite(dir, native, p, action, fresh, in)
			if qerr != nil {
				return ticketView{}, fmt.Errorf("%s acknowledged but readback and queue failed; reconcile before retry: %w", action, qerr)
			}
			fresh.State = item.Status
			return fresh, nil
		}
		return ticketView{}, fmt.Errorf("%s acknowledged, readback failed; check %s before further writes: %w", action, fresh.TicketKey, readErr)
	}
	if err := verifyReadback(action, fresh.Response, out, next.Response); err != nil {
		return ticketView{}, err
	}
	if action == "start" || action == "report" {
		rememberExecution(dir, native, p, next.Response)
	}
	return next, nil
}

func refreshForWrite(p profile, view ticketView, confirm bool) (ticketView, error) {
	fresh, err := readTicket(p, view.TicketKey)
	if err != nil {
		return ticketView{}, err
	}
	if !sameID(fresh.Ticket, view.Ticket) || fresh.Device != view.Device || (view.Session != uuid.Nil && fresh.Session != view.Session) || !sameID(view.Execution, fresh.Execution) || view.Assigned != fresh.Assigned || view.State != fresh.State || fresh.ContextChanged {
		return ticketView{}, fmt.Errorf("execution ownership or state changed; writes stopped")
	}
	if fresh.Version != view.Version && !confirm {
		return ticketView{}, fmt.Errorf("ticket version changed; review before writing")
	}
	if view.Snapshot != nil && fresh.Snapshot != nil && *view.Snapshot != *fresh.Snapshot && !confirm {
		return ticketView{}, fmt.Errorf("snapshot changed from %s to %s; review requirements and retry with --confirm", view.Snapshot, fresh.Snapshot)
	}
	if requirementStamp(view) != requirementStamp(fresh) && !confirm {
		return ticketView{}, fmt.Errorf("requirements or acceptance changed; review the ticket and retry with --confirm")
	}
	return fresh, nil
}

func requirementStamp(view ticketView) string {
	raw, _ := json.Marshal(view.Requirements.Ticket.Definition)
	return string(raw)
}

func workspaceReport(p profile, view ticketView) (json.RawMessage, error) {
	return checkedWorkspace(p, view, false)
}

func checkedWorkspace(p profile, view ticketView, resuming bool) (json.RawMessage, error) {
	return inspectWorkspace(p.call, view, resuming)
}

func inspectWorkspace(call packCall, view ticketView, resuming bool) (json.RawMessage, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	if checkout, err := findCheckout(""); err == nil {
		root = checkout.Root
	}
	report := map[string]any{"checkout": root, "mode": "logical"}
	if view.Requirements.Ticket.Type != "code" {
		return json.Marshal(report)
	}
	overview, err := call("overview", remote.Request{})
	if err != nil {
		return nil, err
	}
	var ctx struct {
		Repository struct {
			ID     int64  `json:"id"`
			Branch string `json:"branch"`
		} `json:"Repository"`
	}
	if json.Unmarshal(overview.Context, &ctx) != nil || ctx.Repository.ID <= 0 {
		return nil, fmt.Errorf("%w: code ticket needs a Hub repository binding", errCheckout)
	}
	name, err := repositoryName(overview)
	origin, gitErr := gitOutput(root, "remote", "get-url", "origin")
	if err != nil || gitErr != nil || !remoteMatches(origin, name) || overview.Session != view.Session || overview.Device != view.Device {
		return nil, fmt.Errorf("%w: checkout origin or session does not match the Hub repository binding", errCheckout)
	}
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("%w: code ticket needs a git checkout", errCheckout)
	}
	base, err := gitOutput(root, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	dirtyOut, err := gitOutput(root, "--no-optional-locks", "status", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("cannot verify checkout status: %w", err)
	}
	dirty := strings.TrimSpace(dirtyOut) != ""
	target := view.Requirements.Ticket.Target
	if target == "" {
		target = view.Requirements.Inherited
	}
	if target == "" {
		target = ctx.Repository.Branch
	}
	if target == "" {
		target = view.Requirements.Repository.Branch
	}
	want := view.Requirements.Ticket.WorkBranch
	if want != "" && branch != want {
		return nil, fmt.Errorf("%w: checkout branch does not match ticket branch %q. %s", errCheckout, safeBranch(want), checkoutHint)
	}
	if branch == target || branch == "HEAD" || branch == "" || target == "" {
		return nil, fmt.Errorf("%w: code work requires an independent branch and known target %q. %s", errCheckout, safeBranch(target), checkoutHint)
	}
	if dirty && !resuming {
		return nil, fmt.Errorf("%w: code ticket start requires a clean checkout. %s", errCheckout, checkoutHint)
	}
	return json.Marshal(map[string]any{
		"checkout":      root,
		"github_id":     ctx.Repository.ID,
		"branch":        branch,
		"target_branch": target,
		"base_commit":   base,
		"dirty":         dirty,
	})
}

func gitOutput(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func missingCompletion(view ticketView, flags lifecycleFlags) []string {
	var missing []string
	def := view.Requirements.Ticket.Definition
	for _, ac := range def.Acceptance {
		if ac.Required && strings.TrimSpace(flags.Evidence[ac.ID]) == "" {
			missing = append(missing, ac.ID)
		}
	}
	if def.Goal != "" || def.GoalSource != "" {
		for _, key := range []string{"goal.status", "goal.result", "goal.evidence", "goal.gaps"} {
			if strings.TrimSpace(flags.Evidence[key]) == "" {
				missing = append(missing, key)
			}
		}
		if flags.Evidence["goal.status"] != "" && flags.Evidence["goal.status"] != "achieved" {
			missing = append(missing, "goal.status=achieved")
		}
	}
	if view.Requirements.Ticket.Type == "code" && view.Requirements.Ticket.Gate == "merged" {
		if flags.PR <= 0 {
			missing = append(missing, "merge.pr")
		}
		if flags.PR > 0 && flags.Head == "" {
			missing = append(missing, "merge.head")
		}
		if flags.PR > 0 && flags.Result == "" {
			missing = append(missing, "merge.result")
		}
	}
	return missing
}

func takePreview(dir string, view ticketView) map[string]any {
	preview := map[string]any{
		"ticket_key":               view.TicketKey,
		"state":                    view.State,
		"continuable_execution_id": view.Continuable,
		"row_version":              view.Version,
		"snapshot_id":              view.Snapshot,
		"confirm_required":         true,
	}
	if view.Continuable != nil {
		for _, state := range loadExecutions(dir) {
			if state.Execution == *view.Continuable {
				preview["previous_execution"] = state
				break
			}
		}
	}
	if checkout, err := findCheckout(""); err == nil {
		preview["workspace"] = checkout.Root
	} else if wd, err := os.Getwd(); err == nil {
		preview["workspace"] = wd
	}
	return preview
}

func lifecycleResult(action string, view ticketView, extra any) map[string]any {
	out := map[string]any{
		"action":       action,
		"ticket_key":   view.TicketKey,
		"ticket_id":    view.Ticket,
		"state":        view.State,
		"row_version":  view.Version,
		"snapshot_id":  view.Snapshot,
		"execution_id": view.Execution,
		"assigned":     view.Assigned,
	}
	if extra != nil {
		out["detail"] = extra
	}
	return out
}
