package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"strings"
	"testing"
)

func TestSuggestionReplay(t *testing.T) {
	for _, test := range []struct{ name, action, key string }{
		{"occupied", "inspect", "DEMO-2"}, {"impact", "inspect", "DEMO-2"}, {"failed", "investigate", "DEMO-1"}, {"none", "wait", ""}, {"stale", "wait", ""}, {"truncated", "inspect", "DEMO-1"}, {"revoked", "", ""}, {"wrong_project", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := fixtureHub(t)
			board := []summaryFields{}
			ids := map[uuid.UUID]string{}
			for i, k := range strings.Fields("DEMO-1 DEMO-2 DEMO-3 DEMO-4 DEMO-5") {
				id := uuid.New()
				ids[id] = k
				state := "todo"
				if i == 0 && test.name == "occupied" {
					state = "in_progress"
				}
				if i > 0 && test.name != "truncated" && !(i == 1 && (test.name == "occupied" || test.name == "impact")) {
					state = "blocked"
				}
				row := summaryFields{"id": id, "key": k, "version": 3, "state": state, "title": "sensitive title"}
				if test.name == "impact" && i > 1 {
					row["dependency_keys"] = map[string]string{"dep": "DEMO-2"}
				}
				board = append(board, row)
			}
			historyRead := false
			call := func(a string, q remote.Request) (remote.Response, error) {
				r := remote.Response{Device: h.device, Session: h.session}
				if q.Key != uuid.Nil {
					t.Fatal("write")
				}
				switch a + "/" + q.Kind {
				case "status/":
					return h.call(a, q)
				case "manage/capabilities":
					ops := map[string]capabilityOperation{}
					for _, op := range []string{"overview", "history", "context", "evidence"} {
						ops["board."+op] = capabilityOperation{Status: "available", Entry: op, Target: "project"}
					}
					if test.name == "revoked" && historyRead {
						delete(ops, "board.context")
					}
					r.Context = wireJSON(capabilityCatalog{Protocol: 1, Workspace: h.workspace, Project: h.project, Actor: h.actor, Operations: ops})
				case "overview/":
					r.Context = wireJSON(summaryFields{"ID": h.project, "Name": "Example", "Goal": "Test", "instruction_revision": "1"})
				case "history/":
					historyRead = true
					r.Context = wireJSON(summaryFields{"project": summaryFields{"id": h.project}, "tasks": board})
				case "context/":
					id := q.Ticket
					snap := uuid.New()
					r.Snapshot = &snap
					r.Ticket = &id
					r.State = "todo"
					r.Version = 3
					r.TicketKey = ids[id]
					project := h.project
					if test.name == "wrong_project" {
						project = uuid.New()
					}
					if test.name == "stale" {
						r.Version++
					}
					r.Context = wireJSON(summaryFields{"ticket": summaryFields{"project_id": project, "id": id}, "leaf": true, "ready": test.name != "none"})
				case "evidence/":
					id := q.Ticket
					r.Ticket = &id
					r.Provenance = "ledger"
					notes := []any{}
					if test.name == "failed" {
						for _, day := range []string{"01", "02"} {
							notes = append(notes, summaryFields{"ID": day, "Observation": summaryFields{"Dimension": "checks", "ObservedAt": "2026-01-" + day + "T00:00:00Z", "Outcome": "fail"}})
						}
					}
					r.Evidence = wireJSON(summaryFields{"Ticket": id, "TicketKey": ids[id], "Observations": notes})
				default:
					t.Fatal("unexpected action", a, q.Kind)
				}
				return r, nil
			}
			var buf bytes.Buffer
			err := suggestNext(h.project, projectAccess{}, call, &buf)
			if test.action == "" {
				if err == nil || buf.Len() > 0 {
					t.Fatal("scope drift")
				}
				return
			}
			var v suggestion
			if err != nil || json.Unmarshal(buf.Bytes(), &v) != nil || v.Choice != test.key || v.Action != test.action || v.Partial != (test.name == "truncated") || strings.Contains(buf.String(), "sensitive title") {
				t.Fatal(err, buf.String())
			}
			if test.name == "impact" {
				measureRead(t, "suggest", "next", buf.Bytes())
			}
			if test.name == "failed" && v.Candidates[0].Checks != "repeated_failure" {
				t.Fatal("missing failure trend")
			}
			t.Logf("first=%s recommendation=%s %s", board[0]["key"], v.Action, v.Choice)
		})
	}
}
