package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type checkScope struct {
	Project uuid.UUID `json:"project_id,omitzero"`
	Device  uuid.UUID `json:"device_id,omitzero"`
}
type diagnosis struct {
	Code      string     `json:"code"`
	Scope     checkScope `json:"scope"`
	Operation string     `json:"operation"`
	State     string     `json:"state"`
	Source    string     `json:"source"`
	Observed  int64      `json:"observed_at"`
	Revision  int        `json:"revision"`
	Reason    string     `json:"reason"`
	Next      string     `json:"next_action"`
}
type doctorStatus struct {
	Project uuid.UUID       `json:"project_id"`
	Scopes  map[string]bool `json:"project_scopes"`
	Memory  bool            `json:"memory_read"`
	Expires time.Time       `json:"expires_at"`
}
type doctorRoute struct {
	checkScope
	Explicit bool     `json:"use_device_flag"`
	Scopes   []string `json:"project_scopes"`
	Create   bool     `json:"project_create"`
	Memory   bool     `json:"memory_read"`
	Current  bool     `json:"current"`
}
type doctorResult struct {
	Schema   int           `json:"schema_version"`
	Projects []doctorRoute `json:"projects"`
	Checks   []diagnosis   `json:"checks"`
}

// Only describe scopes understood by this build. Never echo arbitrary Hub text.
func doctorPermissions(scopes map[string]bool) []string {
	out := []string{}
	for _, key := range strings.Fields("read plan:write claim execution:start execution:report execution:complete instruction:publish spec:publish vault:manage calendar:read calendar:write project:manage review:write") {
		if scopes[key] {
			out = append(out, key)
		}
	}
	return out
}

func doctorJSON(dir, native string, device, project uuid.UUID, out io.Writer) error {
	result := doctorResult{Schema: 1, Projects: []doctorRoute{}}
	now := time.Now().Unix()
	add := func(scope checkScope, code, op, state, source, reason, next string) {
		result.Checks = append(result.Checks, diagnosis{code, scope, op, state, source, now, 1, reason, next})
	}
	finish := func() error {
		add(checkScope{}, "HOOK_WORKING", "hook", "unknown", "client", "no_event_receipt", "Check the host event receipt. Manual commands remain available.")
		return json.NewEncoder(out).Encode(result)
	}
	if dir == "" || native == "" {
		add(checkScope{}, "PROJECT_MATCH", "manual", "unknown", "client", "session_missing", "Run inside the original agent session.")
		return finish()
	}
	var rows []projectAccess
	failures := map[string]int{}
	var selected string
	if project != uuid.Nil {
		// Match the explicit command route exactly, including default-slot fallback.
		slot := existingJoin(dir, "projects", project.String())
		if _, e := os.Stat(slot); os.IsNotExist(e) {
			slot = dir
		}
		probe := projectProbe{selection: &checkoutFile{ID: project, diagnostic: true}, path: slot, device: device}
		if problem := probe.check(native, time.Now().Add(5*time.Second), 4*time.Second); problem != "" {
			if problem == "shadowed" || problem == "invalid_profile" {
				problem = "unconfigured"
			}
			failures[problem]++
		} else {
			selected = slot
			rows = []projectAccess{probe.access}
		}
	} else {
		var err error
		rows, failures, err = probeSelection(dir, native, device, &checkoutFile{diagnostic: true})
		if err != nil {
			rows = nil
			failures = map[string]int{"invalid_profile": 1}
		}
		if len(rows) > 0 {
			checkout, e := findCheckout("")
			if e == nil {
				pinned := device
				if state, ok := checkoutExecution(dir, native); ok && pinned == uuid.Nil {
					pinned = state.Device
				}
				if r, e := resolveCheckoutFromRows(dir, native, checkout, rows, resolveOptions{Pinned: pinned, ReadOnly: true}); e == nil {
					selected = r.Access.slot
				}
			} else if errors.Is(e, errNoCheckout) {
				selected = dir
			}
		}
	}
	if len(rows) == 0 && len(failures) == 0 {
		failures["unconfigured"] = 1
	}
	keys := []string{}
	for reason := range failures {
		keys = append(keys, reason)
	}
	sort.Strings(keys)
	for _, reason := range keys {
		code, state, source, next := "PROJECT_MATCH", "blocked", "hub.status", "Check the selected project and device in Hub Access."
		switch reason {
		case "timeout", "offline", "unavailable":
			state = "unknown"
			next = "Check HTTPS and network connectivity, then rerun the same command."
		case "unsupported":
			code = "CLIENT_COMPATIBLE"
			next = "Compare Hub and CLI protocol versions before retrying."
		case "unauthorized", "credential_inactive", "unconfigured":
			next = "Ask the owner to check this device and project in Hub Access. Keep the same identity."
		}
		if reason == "unconfigured" || reason == "invalid_profile" {
			source = "client"
		}
		add(checkScope{}, code, "manual", state, source, reason, next)
	}
	current := false
	for _, row := range rows {
		live := row.diagnostic
		if live == nil || live.Project != row.Project || row.Device == uuid.Nil || !live.Expires.After(time.Now()) || !live.Scopes["read"] {
			add(checkScope{}, "CLIENT_COMPATIBLE", "manual", "unknown", "hub.status", "incomplete_or_expired_status", "Verify the grant and Hub version.")
			continue
		}
		scope := checkScope{row.Project, row.Device}
		isCurrent := row.slot == selected
		current = current || isCurrent
		result.Projects = append(result.Projects, doctorRoute{scope, row.Explicit, doctorPermissions(live.Scopes), row.Create, live.Memory, isCurrent})
		prefix := "wumode"
		if activeSession.Source == "--session" {
			// Do not export the raw host conversation ID in a shareable diagnostic.
			prefix = `if (!$env:WUMODE_SESSION_ID) { throw "Set the original session prefix first" }; wumode --session "$env:WUMODE_SESSION_ID"`
			if activeSession.Agent == "cursor" {
				prefix = `if ($env:WUMODE_SESSION_ID -notlike "cursor:?*") { throw "Set the original cursor: session first" }; wumode --session "$env:WUMODE_SESSION_ID"`
			}
		}
		if row.Explicit {
			prefix += " --device " + row.Device.String()
		}
		prefix += " --project " + row.Project.String()
		add(scope, "PROJECT_MATCH", "manual", "ready", "hub.status", "authorized", prefix+" status")
		add(scope, "CLIENT_COMPATIBLE", "manual", "ready", "hub.status", "status_protocol_verified", prefix+" capabilities")
	}
	if len(result.Projects) > 0 && !current {
		add(checkScope{}, "PROJECT_MATCH", "manual", "attention", "client", "select_project", "Choose an explicit project command from the verified routes.")
	}
	return finish()
}
