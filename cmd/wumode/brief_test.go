package main

import (
	"encoding/json"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"strings"
	"testing"
)

func TestBriefReadOnly(t *testing.T) {
	for _, failure := range []string{"", "cross", "device", "revoke", "legacy"} {
		h := fixtureHub(t)
		h.failure = failure
		h.reply.LatestProgress = "Bearer sensitive-value"
		h.reply.ContextChanged = true
		b, err := readBrief(h.project, projectAccess{}, "OLD-17", h.call)
		if failure != "" {
			if err == nil {
				t.Fatal(failure)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(b)
		if strings.Contains(string(raw), "sensitive-value") || !strings.Contains(string(raw), "Requirements changed") {
			t.Fatal(string(raw))
		}
		if strings.Join(h.calls, ",") != "status/,manage/capabilities,context/,status/,manage/capabilities" {
			t.Fatal(h.calls)
		}
	}
}
func TestBriefProject(t *testing.T) {
	h := fixtureHub(t)
	call := func(action string, q remote.Request) (remote.Response, error) {
		r := remote.Response{Device: h.device, Session: h.session}
		switch action {
		case "manage":
			r.Context = wireJSON(capabilityCatalog{Protocol: 1, Workspace: h.workspace, Project: h.project, Actor: h.actor, Operations: map[string]capabilityOperation{"board.overview": {Status: "available", Entry: "overview", Target: "project"}}})
		case "overview":
			r.Context = wireJSON(map[string]any{"ID": h.project, "Goal": "Read only"})
		case "status":
			return h.call(action, q)
		default:
			t.Fatal(action)
		}
		return r, nil
	}
	b, err := readBrief(h.project, projectAccess{}, "", call)
	if err != nil || b.Verified["goal"] != "Read only" || len(b.Gaps) < 2 {
		t.Fatal(b, err)
	}
}
