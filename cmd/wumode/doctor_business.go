package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func operationName(op string) string { name, _, _ := strings.Cut(op, "/"); return name }
func validDoctorOperation(op string) bool {
	parts := strings.Split(op, "/")
	if doctorOperations[parts[0]] == "" {
		return false
	}
	n := 1
	switch parts[0] {
	case "dispatch":
		n = 4
	case "message":
		n = 2
	}
	if len(parts) != n {
		return false
	}
	for _, part := range parts[1:] {
		if _, ok := canonicalUUID(part); !ok {
			return false
		}
	}
	return true
}

type messageRef struct {
	Request, Object, Recipient uuid.UUID
	Digest                     [32]byte
}

func messagePath(dir string, p profile, id uuid.UUID) string {
	scope := sha256.Sum256([]byte(p.Native + "\x00" + p.Origin + "\x00" + p.Project.String()))
	return filepath.Join(productJoin(dir, "doctor-messages"), fmt.Sprintf("%x-%s.dpapi", scope, id))
}
func rememberMessage(dir string, p profile, q remote.Request) {
	if q.Key == uuid.Nil || q.Object == uuid.Nil || q.Recipient == uuid.Nil || q.Summary == "" || !filepath.IsAbs(dir) {
		return
	}
	path := messagePath(dir, p, q.Key)
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		_ = saveProtected(path, messageRef{q.Key, q.Object, q.Recipient, sha256.Sum256([]byte(q.Summary))})
	}
}

type businessRead func(string, remote.Request) (remote.Response, error)

func businessProbe(o *doctorObservation, call businessRead, s remote.Response, c capabilityCatalog, slot string, p profile) {
	parts := strings.Split(o.Operation, "/")
	source := "hub.history"
	o.result("RECEIPT_UNKNOWN", source, "unknown", "no_matching_receipt", "Recheck the original request. Do not replay.")
	if !validDoctorOperation(o.Operation) || s.Device == uuid.Nil || s.Session == uuid.Nil {
		return
	}
	allowed := func(key, entry string) bool {
		cap := c.Operations[key]
		if cap.Status == "denied" || cap.Status == "owner_required" {
			o.problem("hub.capabilities", memoryDenied)
			return false
		}
		if cap.Target != "project" || cap.Entry != entry || !slices.Contains([]string{"available", "conditional"}, cap.Status) {
			o.problem("hub.capabilities", errCoreVersion)
			return false
		}
		return true
	}
	read := func(action string, req remote.Request) (remote.Response, bool) {
		v, err := call(action, req)
		if err != nil {
			o.problem(source, err)
			return v, false
		}
		if v.Session != s.Session || v.Device != s.Device {
			o.problem(source, capabilityError("target_mismatch"))
			return v, false
		}
		return v, true
	}
	business := func(key string, input any) (json.RawMessage, bool) {
		if !allowed(key, "manage business "+key) {
			return nil, false
		}
		task, _ := json.Marshal(map[string]any{"operation": key, "input": input})
		r, ok := read("manage", remote.Request{Kind: "business", Task: task})
		return r.Context, ok
	}
	switch parts[0] {
	case "repository":
		source = "hub.projectHealth"
		if raw, ok := business("assistant.projectHealth.repository", struct{}{}); ok {
			o.repositoryHealth(raw)
		}
	case "message":
		id := uuid.MustParse(parts[1])
		var m messageRef
		if readProtected(messagePath(slot, p, id), &m) != nil || m.Request != id || m.Recipient == uuid.Nil || m.Object == uuid.Nil {
			o.Reason = "original_reference_unavailable"
			return
		}
		if !allowed("board.history", "history") {
			return
		}
		r, ok := read("history", remote.Request{Object: m.Object})
		if !ok {
			return
		}
		var data struct {
			Records []struct {
				ID, Recipient uuid.UUID
				Session       uuid.UUID `json:"session_id"`
				Actor         uuid.UUID `json:"actor_id"`
				Version       int
				Kind, Body    string
			}
		}
		if json.Unmarshal(r.Context, &data) != nil {
			return
		}
		sent, received := false, false
		for _, row := range data.Records {
			if row.ID != m.Object {
				continue
			}
			if row.Kind == "message" && row.Version == 1 && row.Session == s.Session && row.Recipient == m.Recipient && row.Actor == c.Actor && m.Digest == sha256.Sum256([]byte(row.Body)) {
				sent = true
			}
			if row.Kind == "receipt" && row.Version == 2 && row.Session == m.Recipient && row.Recipient == s.Session {
				received = true
			}
		}
		if sent {
			o.Evidence = append(o.Evidence, "message:recorded")
			o.Reason = "recorded_delivery_unknown"
			if received {
				o.result("DELIVERED", source, "ready", "recipient_acknowledged", "The recipient acknowledged delivery. This does not prove task completion.")
			}
		}
	case "dispatch":
		ticket, key, device := uuid.MustParse(parts[1]), uuid.MustParse(parts[2]), uuid.MustParse(parts[3])
		raw, ok := business("assistant.history", map[string]uuid.UUID{"TicketID": ticket})
		if !ok {
			return
		}
		var h struct {
			Dispatch struct {
				ID, Device, Execution uuid.UUID
				State                 string
			}
		}
		if json.Unmarshal(raw, &h) != nil || h.Dispatch.ID != key || h.Dispatch.Device != device {
			return
		}
		d := h.Dispatch
		o.Evidence = append(o.Evidence, "dispatch:recorded")
		switch d.State {
		case "queued":
			o.Reason = "dispatched_delivery_unknown"
		case "expired", "cancelled", "stopped", "failed":
			o.result("NOT_COMPLETED", source, "failed", d.State, "Review the original dispatch without repeating it.")
		case "claimed", "running", "needs_input", "waiting", "answered", "paused", "retryable", "resuming":
			o.Reason = "delivered_completion_unknown"
			o.Evidence = append(o.Evidence, "dispatch:received")
		case "done":
			o.Reason = "ticket_done_execution_unverified"
			if d.Execution == uuid.Nil || !allowed("board.evidence", "evidence") {
				return
			}
			result, ok := read("evidence", remote.Request{Ticket: ticket})
			if !ok || result.Ticket == nil || *result.Ticket != ticket || result.Provenance != "ledger" {
				return
			}
			var ev struct {
				Steps    []struct{ Execution uuid.UUID }
				Outcomes []struct{ ID uuid.UUID }
			}
			if json.Unmarshal(result.Evidence, &ev) != nil || len(ev.Outcomes) != 1 || ev.Outcomes[0].ID == uuid.Nil {
				return
			}
			executions := map[uuid.UUID]bool{}
			for _, step := range ev.Steps {
				if step.Execution != uuid.Nil {
					executions[step.Execution] = true
				}
			}
			if len(executions) == 1 && executions[d.Execution] {
				o.result("COMPLETED", "hub.evidence", "ready", "execution_completed", "The original execution has a recorded outcome.")
			}
		}
	}
}
func (o *doctorObservation) repositoryHealth(raw []byte) {
	const src = "hub.projectHealth"
	o.result("RULES_UNKNOWN", src, "unknown", "fresh_rules_unavailable", "Check access and current branch protection.")
	var h struct {
		Project   uuid.UUID `json:"project_id"`
		Operation string
		Expires   int64 `json:"expires_at"`
		Checks    []struct {
			Code, Operation, State, Source, Reason string
			Revision                               int
			Observed                               int64 `json:"observed_at"`
		}
	}
	now := time.Now().Unix()
	if json.Unmarshal(raw, &h) != nil || h.Operation != "repository" || h.Project != o.Scope.Project || len(h.Checks) != 2 || h.Expires <= now || h.Expires > now+60 {
		return
	}
	seen := map[string]string{}
	for _, v := range h.Checks {
		if v.Operation != "repository" || v.Observed < now-60 || v.Observed > now+5 || v.Revision < 0 || seen[v.Code] != "" || !slices.Contains([]string{"PR_ENFORCED", "TICKET_ENFORCED"}, v.Code) {
			return
		}
		if len(seen) != 0 && v.Revision != o.Revision {
			return
		}
		o.Revision = v.Revision
		if v.Source == "Hub" && v.State == "not_applicable" && v.Reason == "unbound_repo" {
			seen[v.Code] = "unbound"
			continue
		}
		if v.Source != "GitHub" || !slices.Contains([]string{"active", "configured", "unknown", "off", "mismatch", "unbound"}, v.Reason) {
			return
		}
		if (v.State == "ready") != (v.Reason == "active") {
			return
		}
		seen[v.Code] = v.Reason
		o.Evidence = append(o.Evidence, v.Code+":"+v.Reason)
	}
	pr, ticket := seen["PR_ENFORCED"], seen["TICKET_ENFORCED"]
	switch {
	case pr == "unbound" && ticket == "unbound" && len(o.Evidence) == 0:
		o.result("NO_REPO", src, "not_applicable", "no_binding", "")
	case pr == "unknown" || ticket == "unknown":
		return
	case pr == "active" && ticket == "active":
		o.result("RULES_ACTIVE", src, "ready", "rules_observed", "Review exceptions separately.")
	default:
		o.result("CHECK_RULES", src, "attention", "enforcement_unproven", "Check required rules, source and exceptions. No test push was made.")
	}
}
