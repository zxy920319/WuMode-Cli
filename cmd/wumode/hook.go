package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// hookCatalogData, hookHarnesses and hookResult are the stable boundary between
// harness-specific entrypoints and WuMode's normal init flow. The catalog is
// intentionally facts only: it does not turn a harness into a supported
// adapter until the adapter and its tests exist.
//
//go:embed hooks/catalog.json
var hookCatalogData []byte

type hookHarness struct {
	ID                string  `json:"id"`
	Label             string  `json:"label"`
	Kind              string  `json:"kind"`
	AdapterStatus     string  `json:"adapter_status"`
	SessionStartEvent *string `json:"session_start_event"`
	Source            string  `json:"source"`
}

type hookCatalog struct {
	SchemaVersion int           `json:"schema_version"`
	Harnesses     []hookHarness `json:"harnesses"`
}

func loadHookCatalog() (hookCatalog, error) {
	var catalog hookCatalog
	err := json.Unmarshal(hookCatalogData, &catalog)
	return catalog, err
}

type hookResult struct {
	Status            string `json:"status,omitempty"`
	ProjectID         string `json:"project_id,omitempty"`
	Next              string `json:"next,omitempty"`
	AdditionalContext string `json:"additional_context"`
}

const hookContextLimit = 800

func safeHookSession(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 160 {
		return "", false
	}
	for i, r := range raw {
		if i == 0 && !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return "", false
		}
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' || r == ':') {
			return "", false
		}
	}
	return raw, true
}

func hookCwd(raw string) (string, error) {
	if raw == "" {
		var err error
		raw, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}
	absolute, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return "", invalid
	}
	return absolute, nil
}

type hookPayload struct {
	HookEventName  string   `json:"hook_event_name"`
	ConversationID string   `json:"conversation_id"`
	SessionID      string   `json:"session_id"`
	Cwd            string   `json:"cwd"`
	WorkspaceRoots []string `json:"workspace_roots"`
}

type hookRequest struct {
	Harness string
	Session string
	Cwd     string
}

func parseHookPayload(harness, sessionFlag, cwdFlag string, stdin io.Reader) (hookRequest, error) {
	request := hookRequest{Harness: harness, Session: strings.TrimSpace(sessionFlag), Cwd: strings.TrimSpace(cwdFlag)}
	if harness == "cursor" {
		raw, err := io.ReadAll(io.LimitReader(stdin, 64<<10+1))
		if err != nil || len(raw) > 64<<10 {
			return hookRequest{}, invalid
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			var payload hookPayload
			if json.Unmarshal(raw, &payload) != nil {
				return hookRequest{}, invalid
			}
			if payload.HookEventName != "" && payload.HookEventName != "sessionStart" && payload.HookEventName != "SessionStart" {
				return hookRequest{}, invalid
			}
			if request.Session == "" {
				request.Session = strings.TrimSpace(payload.ConversationID)
				if request.Session == "" {
					request.Session = strings.TrimSpace(payload.SessionID)
				}
			}
			if request.Cwd == "" {
				request.Cwd = strings.TrimSpace(payload.Cwd)
			}
			// A host working directory may be unrelated to the open workspace.
			// Never resolve a relative path against the hook process directory.
			if len(payload.WorkspaceRoots) > 1 || (request.Cwd != "" && !filepath.IsAbs(request.Cwd)) {
				return hookRequest{}, errAmbiguous
			}
			if len(payload.WorkspaceRoots) == 1 {
				root := strings.TrimSpace(payload.WorkspaceRoots[0])
				if request.Cwd == "" {
					request.Cwd = root
				}
				rel, err := filepath.Rel(root, request.Cwd)
				if !filepath.IsAbs(root) || err != nil || (rel != "." && !filepath.IsLocal(rel)) {
					return hookRequest{}, errAmbiguous
				}
			}
		}
	}
	if request.Session == "" || request.Cwd == "" {
		return hookRequest{}, invalid
	}
	return request, nil
}

func hookIdentity(harness, raw string) (sessionIdentity, error) {
	var id sessionIdentity
	var err error
	switch harness {
	case "cursor":
		id, err = identityFrom("cursor", "hook", raw)
	case "dsh":
		id, err = identityFrom("dsh", "hook", raw)
		id = sharedIdentity(id)
	default:
		return sessionIdentity{}, fmt.Errorf("wumode hook: harness %q has no implemented adapter", harness)
	}
	if err != nil {
		return sessionIdentity{}, err
	}
	return id, nil
}

func hookSessionPrefix(harness, raw string) string {
	if harness == "cursor" {
		return "wumode --session cursor:" + raw
	}
	return ""
}

func prefixHookCommand(next, prefix string) string {
	if prefix != "" {
		return strings.ReplaceAll(next, "wumode ", prefix+" ")
	}
	return next
}

func limitHookContext(text string) string {
	runes := []rune(text)
	if len(runes) <= hookContextLimit {
		return text
	}
	return string(runes[:hookContextLimit-1]) + "…"
}

func makeHookResult(harness, raw string, parsed initResult, ready bool, initErr error) hookResult {
	status := parsed.Status
	if status == "" {
		status = "unavailable"
	}
	prefix := hookSessionPrefix(harness, raw)
	next := strings.TrimSpace(parsed.Next)
	if ready {
		next = "wumode next"
	}
	if next == "" {
		next = "run wumode init manually and check the CLI path"
	}
	next = prefixHookCommand(next, prefix)
	var text string
	if ready {
		project := parsed.ProjectID
		if project == "" {
			project = "bound"
		}
		text = "WuMode ready: project_id=" + project + ". Read only: " + prefixHookCommand("wumode brief --intent overview", prefix) + " (older client: overview). Only for requested changes: " + next
	} else if initErr != nil || status != "ready" {
		text = "WuMode not ready: status=" + status + "; next: " + next
	} else {
		text = "WuMode ready: next: " + next
	}
	if ready {
		text += ". Recheck current instructions, goal, ownership and dependencies before work. Never start the first candidate by default. Push a work branch and open a PR."
		text += " For project setup or key tradeoffs see wumode guide clarify."
		text += " If Memory is authorized, use wumode-memory for relevant preferences and lessons. Check reviews at handoff. A failed or missed review never blocks task delivery."
	}
	return hookResult{Status: status, ProjectID: parsed.ProjectID, Next: next, AdditionalContext: limitHookContext(text)}
}

func runInitForHook(dir, cwd string, id sessionIdentity) (initResult, bool, error) {
	// Only read-only discovery may outlive the host's deadline.
	type reply struct {
		result initResult
		ready  bool
		err    error
	}
	ch := make(chan reply, 1)
	go func() { v, ok, err := discoverProject(dir, cwd, id); ch <- reply{v, ok, err} }()
	select {
	case r := <-ch:
		return r.result, r.ready, r.err
	case <-time.After(4 * time.Second):
		return initResult{Status: "timeout", Next: "continue locally or retry wumode brief later"}, false, errOffline
	}
}
func discoverProject(dir, cwd string, id sessionIdentity) (initResult, bool, error) {
	var out bytes.Buffer
	err := resolveInit(dir, id.Native, cwd, uuid.Nil, uuid.Nil, nil, &out, true)
	var parsed initResult
	decodeErr := json.Unmarshal(out.Bytes(), &parsed)
	if decodeErr != nil {
		return parsed, false, err
	}
	return parsed, err == nil && parsed.Status == "ready", err
}

// hookCommand is intentionally tiny: it normalizes one session-start signal,
// calls the same init that a human or Agent would call, and returns a short
// pointer. It never creates a ticket, calls next, or loads a skill.
func hookCommand(args []string, dir string, stdin io.Reader, stdout io.Writer) error {
	if len(args) > 0 && args[0] == "repair-cursor" {
		return repairCursor(args[1:], stdout)
	}
	if len(args) == 1 && args[0] == "list" {
		_, err := stdout.Write(append(bytes.TrimSpace(hookCatalogData), '\n'))
		return err
	}
	if len(args) == 0 || args[0] != "session-start" {
		return invalid
	}
	var harness, session, cwd string
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		if i+1 >= len(rest) || rest[i+1] == "" || strings.HasPrefix(rest[i+1], "-") {
			return invalid
		}
		switch rest[i] {
		case "--harness":
			if harness != "" {
				return invalid
			}
			harness = rest[i+1]
		case "--agent-session":
			if session != "" {
				return invalid
			}
			session = rest[i+1]
		case "--cwd":
			if cwd != "" {
				return invalid
			}
			cwd = rest[i+1]
		default:
			return invalid
		}
		i++
	}
	catalog, err := loadHookCatalog()
	if err != nil {
		return err
	}
	var selected *hookHarness
	for i := range catalog.Harnesses {
		if catalog.Harnesses[i].ID == harness {
			selected = &catalog.Harnesses[i]
			break
		}
	}
	if selected == nil {
		return fmt.Errorf("wumode hook: unknown harness %q; run wumode hook list", harness)
	}
	if selected.AdapterStatus != "implemented" {
		return fmt.Errorf("wumode hook: harness %q is catalogued but has no implemented adapter", harness)
	}
	request, err := parseHookPayload(harness, session, cwd, stdin)
	if err == errAmbiguous {
		return json.NewEncoder(stdout).Encode(map[string]string{"additional_context": "WuMode: multiple workspace roots or conflicting paths. Select one project using an absolute path before starting work."})
	}
	if err != nil {
		return err
	}
	raw, ok := safeHookSession(request.Session)
	if !ok {
		return invalid
	}
	workspace, err := hookCwd(request.Cwd)
	if err != nil {
		return err
	}
	id, err := hookIdentity(harness, raw)
	if err != nil {
		return err
	}
	parsed, ready, initErr := runInitForHook(dir, workspace, id)
	result := makeHookResult(harness, raw, parsed, ready, initErr)
	if harness == "cursor" {
		// Cursor's sessionStart response is the additional_context envelope.
		// Keep stdout limited to that single field.
		err := json.NewEncoder(stdout).Encode(map[string]string{"additional_context": result.AdditionalContext})
		if err == nil {
			recordCursorEvent(dir)
		}
		return err
	}
	return json.NewEncoder(stdout).Encode(result)
}
