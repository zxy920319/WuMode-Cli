package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestDoctorLostReceipts(t *testing.T) {
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	slot := t.TempDir()
	p := profile{Project: uuid.New(), Native: uuid.NewString(), Origin: "https://fixture.invalid"}
	s := remote.Response{Device: uuid.New(), Session: uuid.New()}
	c := capabilityCatalog{Actor: uuid.New(), Operations: map[string]capabilityOperation{}}
	for key, entry := range map[string]string{"assistant.history": "manage business assistant.history", "board.evidence": "evidence", "board.history": "history"} {
		c.Operations[key] = capabilityOperation{Status: "available", Entry: entry, Target: "project"}
	}
	ticket, key, device, execution := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	dispatch := "dispatch/" + ticket.String() + "/" + key.String() + "/" + device.String()
	msg := remote.Request{Kind: "message", Object: uuid.New(), Key: uuid.New(), Recipient: uuid.New(), Summary: "private body"}
	rememberMessage(slot, p, msg)
	for mode, want := range map[string]string{"queued": "dispatched_delivery_unknown", "running": "delivered_completion_unknown", "done": "execution_completed", "other": "no_matching_receipt", "wrong_execution": "ticket_done_execution_unverified", "message": "recorded_delivery_unknown", "receipt": "recipient_acknowledged", "other_sender": "no_matching_receipt", "owner": "access_denied"} {
		t.Run(mode, func(t *testing.T) {
			o := doctorObservation{diagnosis: diagnosis{Operation: dispatch}}
			if mode == "message" || mode == "receipt" || mode == "other_sender" {
				o.Operation = "message/" + msg.Key.String()
			}
			if mode == "owner" {
				original := c.Operations["assistant.history"]
				defer func() { c.Operations["assistant.history"] = original }()
				c.Operations["assistant.history"] = capabilityOperation{Status: "owner_required"}
			}
			call := func(action string, q remote.Request) (remote.Response, error) {
				r := s
				if q.Key != uuid.Nil || mode == "owner" {
					t.Fatal("write or unauthorized call")
				}
				switch action {
				case "manage":
					var b struct {
						Operation string
						Input     struct{ TicketID uuid.UUID }
					}
					if q.Kind != "business" || json.Unmarshal(q.Task, &b) != nil || b.Operation != "assistant.history" || b.Input.TicketID != ticket {
						t.Fatal("invalid lookup")
					}
					id, state := key, mode
					if mode == "other" {
						id = uuid.New()
					}
					if mode == "wrong_execution" {
						state = "done"
					}
					r.Context = raw(map[string]any{"dispatch": map[string]any{"state": state, "id": id, "device": device, "execution": execution}})
				case "evidence":
					if q.Ticket != ticket {
						t.Fatal("ticket")
					}
					x := execution
					if mode == "wrong_execution" {
						x = uuid.New()
					}
					r.Ticket = &ticket
					r.Provenance = "ledger"
					r.Evidence = raw(map[string]any{"Steps": []any{map[string]any{"Execution": x}}, "Outcomes": []any{map[string]any{"ID": uuid.New()}}})
				case "history":
					if q.Object != msg.Object {
						t.Fatal("object")
					}
					actor := c.Actor
					if mode == "other_sender" {
						actor = uuid.New()
					}
					rows := []any{map[string]any{"kind": "message", "id": msg.Object, "session_id": s.Session, "actor_id": actor, "recipient": msg.Recipient, "version": 1, "body": msg.Summary}}
					if mode != "message" {
						rows = append(rows, map[string]any{"kind": "receipt", "version": 2, "id": msg.Object, "recipient": s.Session, "session_id": msg.Recipient})
					}
					r.Context = raw(map[string]any{"records": rows})
				default:
					t.Fatal("unexpected action")
				}
				return r, nil
			}
			businessProbe(&o, call, s, c, slot, p)
			if o.Reason != want {
				t.Fatal(o)
			}
		})
	}
}
func TestDoctorHealthFreshness(t *testing.T) {
	for _, mode := range []string{"configured", "unknown", "stale", "mismatch"} {
		id := uuid.New()
		now := time.Now().Unix()
		o := doctorObservation{diagnosis: diagnosis{Scope: checkScope{Project: id}}}
		if mode == "stale" {
			now -= 120
		}
		reason := mode
		if mode == "stale" {
			reason = "configured"
		}
		check := func(code, state, why string) any {
			return map[string]any{"code": code, "source": "GitHub", "state": state, "reason": why, "observed_at": now, "operation": "repository", "revision": 5}
		}
		b, _ := json.Marshal(map[string]any{"project_id": id, "operation": "repository", "expires_at": now + 30, "checks": []any{check("PR_ENFORCED", "ready", "active"), check("TICKET_ENFORCED", "attention", reason)}})
		o.repositoryHealth(b)
		if o.State == "ready" || ((mode == "unknown" || mode == "stale") != (o.State == "unknown")) {
			t.Fatal(o)
		}
	}
}
