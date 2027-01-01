package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestWorkRead(t *testing.T) {
	req, err := parsePackRequest(strings.NewReader(`{"purpose":"work","ticket_keys":["OLD-17"],"memory":"off"}`))
	if err != nil || req.Mode != "full" {
		t.Fatal(req, err)
	}
	h := fixtureHub(t)
	view, err := readWork(req, h.project, projectAccess{}, handoffFixture(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(view)
	text := string(raw)
	for _, want := range []string{"OLD-17", "AC-1", "AC-2", "Report count pending verification", "abc"} {
		if !strings.Contains(text, want) {
			t.Fatal(want, text)
		}
	}
	for _, ban := range []string{"handoff/", "canary", "snapshot_id", "row_version", "publication_versions"} {
		if strings.Contains(text, ban) {
			t.Fatal(ban)
		}
	}
	for _, bad := range []string{`{"ticket_keys":["OLD-17"]}`, `{"purpose":"work","ticket_keys":["OLD-17","OLD-17"]}`, `{"purpose":"work","ticket_keys":[]}`, `{"purpose":"work","ticket_keys":["OLD-17"],"ticket_key":"OLD-17"}`, `{"purpose":"work","mode":"preview","ticket_keys":["OLD-17"]}`} {
		if _, err := parsePackRequest(strings.NewReader(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestWorkRechecksAccessBeforeReturningText(t *testing.T) {
	h := fixtureHub(t)
	req := packRequest{Keys: []string{"OLD-17"}, Purpose: "work", Mode: "full", Budget: 64000, Memory: "off"}
	fixture := handoffFixture(t)
	checked := false
	call := func(action string, q remote.Request) (remote.Response, error) {
		if action == "status" {
			if checked {
				return remote.Response{}, coreHTTPError(403)
			}
			checked = true
		}
		return fixture(action, q)
	}
	view, err := readWork(req, h.project, projectAccess{}, call, nil)
	if err == nil || len(view.Tickets) != 0 || len(view.Shared) != 0 {
		t.Fatal("released text after denial")
	}
}

func TestWorkRecallUsesOnlyExplicitTopics(t *testing.T) {
	var v packView
	v.Ticket.Title = "Calendar PostgreSQL API"
	v.Ticket.Tags = wireJSON([]string{"History"})
	v.Ticket.Definition.Description = "核实 decision:calendar"
	plan := planRecall(packRequest{Purpose: "work"}, v)
	if len(plan.Queries) != 1 || !plan.Explicit["decision:calendar"] {
		t.Fatal(plan)
	}
}
