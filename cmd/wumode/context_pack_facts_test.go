package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func handoffFixture(t *testing.T) packCall {
	t.Helper()
	h := fixtureHub(t)
	h.reply.LatestProgress = "unverified-context-canary"
	ticket, snapshot := h.reply.Ticket.String(), h.reply.Snapshot.String()
	hash := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	const summary = "Report count pending verification."
	f := pack.Facts{Schema: pack.FactsSchema, TicketID: ticket, SnapshotID: snapshot, RowVersion: h.reply.Version, Revision: hash("revision-1"), AsOf: "2026-12-27T12:00:00Z", State: h.reply.State, Execution: "unknown", Base: "unknown", Next: "review_requirements", Stop: "unknown",
		Progress:   &pack.Fact{ID: "00000000-0000-4000-8000-000000000033", Kind: "progress", Version: hash(summary), Source: "agent_report", Outcome: "unknown", Summary: summary, Snapshot: snapshot},
		Acceptance: map[string]string{"AC-1": "check-1", "AC-2": "unknown"}, Availability: map[string]string{"progress": "recorded", "checks": "recorded"},
		Records: []pack.Fact{{ID: "check-1", Kind: "checks", Source: "provider_verified", Outcome: "pass", Version: hash("test"), Snapshot: snapshot}},
	}
	trace := map[string]any{"Ticket": ticket, "TicketKey": h.reply.TicketKey, "Steps": []any{map[string]string{"Snapshot": snapshot, "Digest": hash("snapshot")}},
		"Observations": []any{map[string]any{"ID": "check-1", "Source": "provider_verified", "Observation": map[string]any{"Dimension": "checks", "Outcome": "pass", "Digest": hash("test"), "Subject": map[string]string{"SnapshotSHA256": hash("snapshot"), "ProjectID": h.project.String(), "TicketID": ticket, "SnapshotID": snapshot}}}},
		"Legacy":       []string{"private-legacy-canary"},
	}
	return func(action string, q remote.Request) (remote.Response, error) {
		res := remote.Response{Device: h.device, Session: h.session, Ticket: h.reply.Ticket}
		switch action {
		case "context-facts":
			if q.Ticket != *h.reply.Ticket || q.Snapshot != *h.reply.Snapshot || q.Version != h.reply.Version || q.Key != uuid.Nil || q.Kind != "" && q.Kind != "report" {
				t.Errorf("unbound facts read")
				return res, errDenied
			}
			res.Context = wireJSON(f)
		case "evidence":
			if q.Ticket != *h.reply.Ticket || q.Key != uuid.Nil || q.Kind != "" {
				t.Errorf("unbound evidence read")
				return res, errDenied
			}
			res.Evidence = wireJSON(trace)
			res.Provenance = "ledger"
			res.TicketKey = h.reply.TicketKey
		case "manage":
			if q.Kind != "capabilities" {
				t.Errorf("unexpected management action")
				return res, errDenied
			}
			ops := map[string]capabilityOperation{}
			for _, name := range []string{"context", "context-facts", "evidence"} {
				ops["board."+name] = capabilityOperation{Status: "conditional", Entry: name, Target: "project", Reason: "check_target", Next: "Check target"}
			}
			res.Context = wireJSON(capabilityCatalog{Protocol: 1, Workspace: h.workspace, Project: h.project, Actor: h.actor, Operations: ops})
		case "status":
			res, _ = h.call(action, q)
			var status map[string]any
			json.Unmarshal(res.Context, &status)
			status["context_facts_v1"] = true
			res.Context = wireJSON(status)
		case "context":
			if q.TicketKey != "" {
				h.reads = 0
			}
			return h.call(action, q)
		default:
			t.Errorf("unexpected action %s", action)
			return res, errDenied
		}
		return res, nil
	}
}

func TestPackFactsHandoff(t *testing.T) {
	for _, format := range []string{"markdown", "json"} {
		h := fixtureHub(t)
		fixture := handoffFixture(t)
		var calls []string
		call := func(a string, q remote.Request) (remote.Response, error) {
			calls = append(calls, a+"/"+q.Kind)
			return fixture(a, q)
		}
		res, err := readPack(packRequest{Mode: "full", Key: "OLD-17", Format: format, Memory: "off"}, h.project, projectAccess{}, call)
		if err != nil || res.Basis.FactsRevision == "" {
			t.Fatal(err, res.Missing)
		}
		if !slices.Equal(calls, []string{"status/", "manage/capabilities", "context/", "context-facts/", "evidence/", "context/", "context-facts/", "status/", "manage/capabilities"}) {
			t.Fatal(calls)
		}
		text := string(wireJSON(res.Payload))
		for _, want := range []string{"abc", "Report count pending verification", "verified pass", "AC-1", "AC-2"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %s: %s", want, text)
			}
		}
		for _, ban := range []string{"canary", "未读取独立验收证据", "仅列引用"} {
			if strings.Contains(text, ban) {
				t.Fatal(ban)
			}
		}
	}
}

func TestPackFactsPublicationSafety(t *testing.T) {
	for _, scenario := range []string{"pages", "work-pages", "link", "sensitive", "expand"} {
		t.Run(scenario, func(t *testing.T) {
			h := fixtureHub(t)
			fixture := handoffFixture(t)
			if strings.HasSuffix(scenario, "pages") {
				h.paged()
			}
			expanded := false
			call := func(action string, q remote.Request) (remote.Response, error) {
				if action == "context" && q.Kind == "publication" {
					out, err := h.call(action, q)
					identity, _ := fixture("status", remote.Request{})
					out.Device, out.Session = identity.Device, identity.Session
					return out, err
				}
				out, err := fixture(action, q)
				if action == "context" {
					if strings.HasSuffix(scenario, "pages") {
						out.Context = h.reply.Context
					} else {
						var v packView
						json.Unmarshal(out.Context, &v)
						v.Ticket.Definition.Description = "详见 https://example.invalid/info，保留原始记录。"
						if scenario == "sensitive" {
							v.Ticket.Definition.Description += "\nBearer hidden-canary"
						}
						out.Context = wireJSON(v)
					}
				}
				if action == "context-facts" && scenario == "expand" {
					var f pack.Facts
					json.Unmarshal(out.Context, &f)
					if q.Kind == "" {
						f.Progress.Omitted = true
						f.Progress.Summary = ""
					} else {
						expanded = q.Object.String() == f.Progress.ID
					}
					out.Context = wireJSON(f)
				}
				return out, err
			}
			purpose := "handoff"
			if scenario == "work-pages" {
				purpose = "work"
			}
			got, err := readPack(packRequest{Mode: "full", Purpose: purpose, Key: "OLD-17", Memory: "off", Budget: 128000}, h.project, projectAccess{}, call)
			if scenario == "sensitive" {
				if err == nil || got.Payload != nil {
					t.Fatal("sensitive full returned")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			body := string(wireJSON(got.Payload))
			if strings.Contains(body, "example.invalid") || scenario == "link" && !strings.Contains(body, "保留原始记录") || strings.HasSuffix(scenario, "pages") && (!strings.Contains(body, pageText()) || h.pages != 3) || scenario == "expand" && (!expanded || !strings.Contains(body, "Report count pending verification")) {
				t.Fatal("lost formal body, exposed link or missed authorized expansion")
			}
		})
	}
}

func TestPackFactsRequireMemorySnapshot(t *testing.T) {
	for _, mode := range []string{"preview", "full"} {
		lab, r, v := memoryLab(t)
		lab.scenario = "missing-snapshot"
		lab.lists["Waza"] = []memoryHit{lab.hit("reference:authorized", 1, "synthetic")}
		var in pack.Input
		if err := r.knowledge(packRequest{Mode: mode, Topics: []string{"Waza"}}, v, &in); err != nil {
			t.Fatal(err)
		}
		if len(in.Missing) == 0 || in.Basis.MemorySnapshot != "" || len(in.Blocks) > 0 || len(lab.queries) != 0 {
			t.Fatal(mode, in.Missing)
		}
	}
}
func TestPackFactsRecheck(t *testing.T) {
	for _, name := range []string{"once", "always", "wrong-observation", "wrong-ticket", "revoke", "old-version", "as-of", "denied"} {
		t.Run(name, func(t *testing.T) {
			fixture := handoffFixture(t)
			reads := 0
			call := func(a string, q remote.Request) (remote.Response, error) {
				out, err := fixture(a, q)
				switch a {
				case "context-facts":
					reads++
					if name == "denied" {
						return out, coreHTTPError(403)
					}
					if name == "revoke" && reads == 2 {
						return out, coreHTTPError(401)
					}
					var f pack.Facts
					json.Unmarshal(out.Context, &f)
					if name == "once" && reads == 2 || name == "always" && reads%2 == 0 {
						f.Revision = strings.Repeat("a", 64)
					}
					if name == "old-version" {
						f.RowVersion--
					}
					if name == "as-of" && reads == 2 {
						f.AsOf = "2026-12-27T12:00:01Z"
					}
					out.Context = wireJSON(f)
				case "evidence":
					if name == "wrong-ticket" {
						id := uuid.New()
						out.Ticket = &id
					}
					if name == "wrong-observation" {
						out.Evidence = []byte(strings.Replace(string(out.Evidence), `"Outcome":"pass"`, `"Outcome":"fail"`, 1))
					}
				}
				return out, err
			}
			got, err := readPack(packRequest{Key: "OLD-17", Mode: "full", Memory: "off"}, fixtureHub(t).project, projectAccess{}, call)
			switch name {
			case "once", "as-of":
				if err != nil || name == "once" && reads != 4 || name == "as-of" && reads != 2 {
					t.Fatal(err, reads)
				}
			case "wrong-ticket", "revoke", "denied":
				if err == nil || packFailure(err).Code != "access_denied" || got.Payload != nil || reads > 2 {
					t.Fatal(err, reads)
				}
			default:
				if err == nil || packFailure(err).Code != "source_changed" || got.Payload != nil || reads > 4 {
					t.Fatal(err, reads)
				}
			}
		})
	}
}
