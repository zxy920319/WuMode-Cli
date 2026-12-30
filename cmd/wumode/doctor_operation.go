package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// New operations are opt-in. The v1 summary remains independent and cheap.
var doctorOperations = map[string]string{
	"codex.login":          "The installed Codex CLI confirms its own login.",
	"cursor.hook":          "Verify the protected local Cursor SessionStart registration and a fresh receipt.",
	"repository":           "Read current PR and ticket enforcement via the project's authorized health endpoint.",
	"dispatch":             "Use dispatch/<ticket UUID>/<dispatch request UUID>/<Deck device UUID>. Confirm execution and completion from history and the evidence ledger.",
	"message":              "Use message/<request UUID>. Confirm delivery of a project message via the original recipient receipt. Never resend.",
	"workspace.open":       "Open the pinned README through the single relative folder in ~/Workspaces/WuMode.code-workspace.",
	"cli":                  "The executable selected by PATH is this build.",
	"skills":               "All official files match the embedded manifest.",
	"hook":                 "A fresh host SessionStart has a matching receipt.",
	"deck.capabilities":    "Reconnect to a trusted standalone Deck and read its capabilities on a fresh transport.",
	"deck.status":          "The registered Deck process is running in this session.",
	"status":               "Live status confirms the original device, project and current read grant.",
	"capabilities":         "The same actor can read a compatible Hub capabilities catalog.",
	"memory.status":        "The original Memory binding passes the live read check.",
	"memory.local-charter": "Read the shared charter at the live local Git head through the original project.",
}

type doctorTarget struct {
	dir, home, native string
	scope             checkScope
	base              string
}
type doctorObservation struct {
	diagnosis
	Run         uuid.UUID `json:"run_id"`
	Actor       uuid.UUID `json:"actor_id,omitzero"`
	Workspace   uuid.UUID `json:"workspace_id,omitzero"`
	Condition   string    `json:"success_condition"`
	Alternative string    `json:"alternative"`
	Installed   string    `json:"installed_version"`
	Running     string    `json:"running_version"`
	Expected    string    `json:"expected_version"`
	Required    string    `json:"required_capability"`
	Evidence    []string  `json:"evidence,omitempty"`
}

func operationCommand(t doctorTarget, args []string, out io.Writer) error {
	if len(args) > 0 && args[len(args)-1] == "--json" {
		args = args[:len(args)-1]
	}
	if slices.Equal(args, []string{"operations"}) {
		return json.NewEncoder(out).Encode(doctorOperations)
	}
	if len(args) == 3 && (args[0] == "protect" || args[0] == "forget") && args[1] == "--for" {
		if args[2] == "workspace.open" {
			return (workspaceRepair{t}).protect(args[0], out)
		}
		return (hostRepair{t, args[2]}).protectHost(args[0], out)
	}
	if len(args) > 0 && args[0] != "--for" {
		return t.runCommand(args, out)
	}
	if len(args) != 2 || args[0] != "--for" || !validDoctorOperation(args[1]) {
		return invalid
	}
	return json.NewEncoder(out).Encode(t.probe(args[1]))
}

func (t doctorTarget) probe(op string) doctorObservation {
	o := doctorObservation{diagnosis: diagnosis{Scope: t.scope, Operation: op, Revision: 1}, Run: uuid.New(), Condition: doctorOperations[operationName(op)], Required: op, Installed: "unknown", Running: "unknown", Expected: "unknown", Alternative: "Local CLI help and skill inventory remain independent."}
	switch op {
	case "codex.login":
		o.result("CODEX_LOGIN", "codex", "unknown", "login_unverified", "Check the local Codex installation and account.")
		if exe, err := codexBinary(); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if data, err := exec.CommandContext(ctx, exe, "--version").Output(); err == nil {
				if version := regexp.MustCompile(`\b[0-9]+\.[0-9]+\.[0-9]+\b`).FindString(string(data)); version != "" {
					o.Installed = version
				}
				var exit *exec.ExitError
				err = exec.CommandContext(ctx, exe, "login", "status").Run()
				if err == nil {
					o.result("CODEX_LOGIN", "codex", "ready", "authenticated", "Check the required tool permission separately.")
				} else if errors.As(err, &exit) && exit.ExitCode() == 1 {
					o.result("ACCESS_DENIED", "codex", "blocked", "login_required", "Sign in through Codex on this computer.")
				}
			}
		}
	case "cursor.hook":
		if !t.protectedHook(&o) {
			o.result("HOOK_WORKING", "cursor.sessionStart", "unknown", "no_event_receipt", "Protect the working Cursor registration or start a fresh session.")
		}
	case "workspace.open":
		(workspaceRepair{t}).probeWorkspace(&o)
	case "cli", "hook", "skills", "deck.status", "deck.capabilities":
		t.localProbe(&o)
	default:
		t.hubProbe(&o)
	}
	o.Observed = time.Now().Unix()
	return o
}

func (o *doctorObservation) result(code, source, state, reason, next string) {
	o.Code, o.Source, o.State, o.Reason, o.Next = code, source, state, reason, next
}
func (o *doctorObservation) problem(source string, err error) {
	reason := capabilityProblem(err)
	switch {
	case errors.Is(err, memoryMissing):
		o.result("READ_FAILED", source, "failed", "not_found", "Verify the original reference and project mapping. A 404 does not establish missing membership.")
	case errors.Is(err, errCharterLag), errors.Is(err, memoryLag), errors.Is(err, memoryChanged):
		o.result("INDEX_STALE", source, "blocked", "index_or_snapshot_changed", "Wait for sync and reread the same reference.")
	case errors.Is(err, memoryDenied), reason == "unauthorized", reason == "credential_inactive":
		o.result("ACCESS_DENIED", source, "blocked", "access_denied", "Ask the owner to check the original device and required scope. Do not switch identities.")
	case reason == "target_mismatch":
		o.result("TARGET_MISMATCH", source, "blocked", reason, "Check the original project and device.")
	default:
		if errors.Is(err, memoryDown) {
			reason = "unavailable"
		}
		o.result("UNVERIFIED", source, "unknown", reason, "Check connectivity, protocol support and original binding.")
	}
}
func (t doctorTarget) hubProbe(o *doctorObservation) {
	if t.scope.Project == uuid.Nil || t.native == "" || t.dir == "" {
		o.result("PROJECT_REQUIRED", "client", "blocked", "explicit_route_required", "Use the original session and --project, plus --device for a non-default route.")
		return
	}
	slot := productJoin(t.dir, "projects", t.scope.Project.String())
	if _, err := os.Stat(slot); os.IsNotExist(err) {
		slot = t.dir
	}
	p, err := threadProfile(slot, t.native)
	if err != nil || p.Project != t.scope.Project {
		o.problem("client", errUnresolved)
		return
	}
	s, err := p.call("status", remote.Request{})
	if err != nil {
		o.problem("hub.status", err)
		return
	}
	var v struct {
		doctorStatus
		Workspace uuid.UUID `json:"workspace_id"`
		Protocol  int       `json:"capabilities_version"`
		Build     string    `json:"build"`
	}
	if json.Unmarshal(s.Context, &v) != nil || v.Project != p.Project || v.Workspace == uuid.Nil || t.scope.Device != uuid.Nil && s.Device != t.scope.Device {
		o.problem("hub.status", errUnresolved)
		return
	}
	o.Installed = clientVersion()
	if receiptSHA.MatchString(v.Build) {
		o.Running = v.Build
		o.Evidence = append(o.Evidence, "hub.status:build")
	} else {
		o.Evidence = append(o.Evidence, "hub.status:build_unknown")
	}
	o.Scope.Device = s.Device
	o.Workspace = v.Workspace
	if !v.Scopes["read"] || !v.Expires.After(time.Now()) {
		o.problem("hub.status", errDenied)
		return
	}
	o.Evidence = append(o.Evidence, "hub.status:verified")
	if o.Operation == "status" {
		o.result("ACCESS_OK", "hub.status", "ready", "live_read_grant", "Continue with the original operation.")
		return
	}
	if v.Protocol != 1 {
		o.problem("hub.status", errCoreVersion)
		return
	}
	catalog, err := p.readCatalog(s, v.Workspace)
	if err != nil {
		o.problem("hub.capabilities", err)
		return
	}
	o.Actor = catalog.Actor
	o.Evidence = append(o.Evidence, "hub.capabilities:v1")
	if o.Operation == "capabilities" {
		o.result("PROTOCOL_OK", "hub.capabilities", "ready", "protocol_verified", "Check the requested operation's prerequisites.")
		return
	}
	switch operationName(o.Operation) {
	case "repository", "dispatch", "message":
		businessProbe(o, p.call, s, catalog, slot, p)
		return
	}
	if !v.Memory {
		o.problem("hub.status", memoryDenied)
		return
	}
	product, err := load(productJoin(t.dir, "products", "memory", p.Project.String()+".dpapi"))
	if err == nil && product.Origin != p.Origin && product.Origin == p.PreviousOrigin && p.Anchor != nil && p.Anchor.Device == s.Device && product.Native == s.Device.String() && product.Project == p.Project {
		o.result("BINDING_MOVED", "client", "failed", "previous_memory_origin", "Verify continuity with the original grant and reconnect Memory.")
		return
	}
	if err != nil || p.memoryIdentity(product) != nil || product.Native != s.Device.String() {
		o.result("BINDING", "client", "blocked", "memory_binding_missing_or_mismatched", "Check the original local Memory binding.")
		return
	}
	if err = p.memory(product, s.Device, "status", nil, io.Discard); err != nil {
		o.problem("memory.status", err)
		return
	}
	o.Evidence = append(o.Evidence, "memory.status:read")
	if o.Operation == "memory.status" {
		o.result("MEMORY_ACCESS", "memory.status", "ready", "read_scope_verified", "Check the actual document separately.")
		return
	}
	cap := catalog.Operations[o.Operation]
	if cap.Status == "denied" || cap.Status == "owner_required" {
		o.problem("hub.capabilities", memoryDenied)
		return
	}
	if cap.Target != "project" || cap.Entry != "memory local-charter" || (cap.Status != "conditional" && cap.Status != "available") {
		o.problem("hub.capabilities", errCoreVersion)
		return
	}
	var data bytes.Buffer
	if err = p.memoryMode(product, s.Device, "local-charter", nil, &data, true); err != nil {
		o.problem(o.Operation, err)
		return
	}
	// readCharter already checked document identity, origin, content and index.
	var doc struct{ Commit string }
	if json.Unmarshal(data.Bytes(), &doc) != nil || len(doc.Commit) != 40 {
		o.problem(o.Operation, invalid)
		return
	}
	o.Running = doc.Commit
	o.Expected = doc.Commit
	o.result("CHARTER_READ", o.Operation, "ready", "document_at_local_head", "Continue work with the verified charter.")
}

func (t doctorTarget) localProbe(o *doctorObservation) {
	switch o.Operation {
	case "cli":
		o.Running = clientVersion()
		exe, e := os.Executable()
		info, err := os.Stat(exe)
		name := "wumode"
		if strings.EqualFold(filepath.Ext(exe), ".exe") {
			name += ".exe"
		}
		resolved, lookupErr := exec.LookPath(name)
		selected, statErr := os.Stat(resolved)
		matches := 0
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if !filepath.IsAbs(dir) {
				continue
			}
			if entry, err := os.Stat(filepath.Join(dir, name)); err == nil && entry.Mode().IsRegular() {
				matches++

			}
		}
		if matches > 1 {
			o.Evidence = append(o.Evidence, "multiple_path_entries")
		}
		if e != nil || err != nil || lookupErr != nil || statErr != nil || !os.SameFile(info, selected) {
			o.result("CLI_PATH", "client.path", "failed", "executable_mismatch", "Check the PATH order and trusted installation.")
			return
		}
		o.Installed = o.Running
		o.result("CLI_PATH", "client.path", "ready", "same_executable", "Check the required operation for protocol compatibility.")
	case "skills":
		r, err := inspectSkills(t.home, "")
		if err != nil {
			o.result("SKILLS", "client.manifest", "unknown", "inventory_unavailable", "Check access to the host skill directory.")
			return
		}
		for _, f := range r.Files {
			if f.Status != "current" {
				o.Evidence = append(o.Evidence, f.Path+":"+f.Status)
			}
		}
		if !r.Current {
			o.result("SKILLS", "client.manifest", "attention", "manifest_differs", "Preserve custom files and compare with skill list.")
			return
		}
		o.result("SKILLS", "client.manifest", "ready", "manifest_matches", "Use the original host to confirm discovery.")
	case "hook":
		t.hookObservation(o)
	case "deck.status", "deck.capabilities":
		inv := deckInventory()
		o.deckObservation(inv)
		if o.Operation == "deck.capabilities" && inv.Installation == "registered" {
			if inv.Process == "not_running" {
				o.result("DECK_DISCONNECTED", "client.registration", "attention", "standalone_session_needed", "Use repair to open a bounded headless session.")
			} else {
				o.result("DECK_IN_USE", "client.process", "unknown", "resident_or_unverified", "Keep the existing host and its tasks running. Use the independent CLI.")
			}
		}
	}
}
func (o *doctorObservation) deckObservation(d deckStatus) {
	if d.Version != "" {
		o.Installed = d.Version
	}
	switch {
	case d.Installation == "not_installed" || d.Installation == "unsupported":
		o.result("DECK", "client.registration", "not_applicable", "optional_component_absent", "Use the standalone CLI.")
	case d.Installation == "registered" && d.Process == "running":
		o.result("DECK", "client.process", "ready", "process_observed", "Check Deck capabilities separately before use.")
	case d.Installation == "registered" && d.Process == "not_running":
		o.result("DECK", "client.process", "failed", "not_running", "Check the registered Deck service.")
	default:
		o.result("DECK", "client.registration", "unknown", "registration_or_process_unverified", "Check Deck registration.")
	}
}
func (t doctorTarget) hookObservation(o *doctorObservation) {
	agent := currentIdentity(t.native).Agent
	if agent == "cursor" && t.protectedHook(o) {
		return
	}
	if agent != "cursor" && agent != "codex" {
		o.result("HOOK_WORKING", "client", "unknown", "host_unverified", "Check the original host's hook support.")
		return
	}
	file, err := os.Open(filepath.Join(t.home, "."+agent, "hooks.json"))
	if os.IsNotExist(err) {
		o.result("HOOK_WORKING", "client", "not_applicable", "no_user_registration", "Manual commands remain available. Check project hooks separately.")
		return
	}
	if err != nil {
		o.result("HOOK_WORKING", "client", "unknown", "registration_unreadable", "Inspect host settings.")
		return
	}
	defer file.Close()
	b, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	var config struct {
		Hooks struct{ SessionStart []json.RawMessage }
	}
	if err != nil || len(b) > 1<<20 || json.Unmarshal(b, &config) != nil {
		o.result("HOOK_WORKING", "client", "unknown", "registration_unreadable", "Inspect host settings.")
		return
	}
	for _, entry := range config.Hooks.SessionStart {
		if strings.Contains(string(entry), "hook session-start --harness "+agent) {
			o.Evidence = append(o.Evidence, "user_registration_present")
			break
		}
	}
	o.result("HOOK_WORKING", "client", "unknown", "no_event_receipt", "Check a fresh SessionStart receipt. Manual commands remain available.")
}
