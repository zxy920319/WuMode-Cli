package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCompactSuggestions(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		s := suggestion{Total: 5, Candidates: []suggestionRow{{Key: "T-1", Reason: "blocked"}, {Key: "T-2", Reason: "already_in_progress"}, {Key: "T-3", Reason: "group"}, {Key: "T-4", Reason: "investigate", Checks: "failed"}, {Key: "T-5", Reason: "ready_for_review", Dependents: 3, Version: 9007199254740993}}, Limits: []string{"new safety warning"}, Basis: summaryFields{"revision": int64(9007199254740993)}}
		s.choose(conflict)
		raw, _ := json.Marshal(s)
		var b bytes.Buffer
		if err := renderView("compact", "next", raw, nil, &b); err != nil {
			t.Fatal(err)
		}
		var got suggestion
		if json.Unmarshal(b.Bytes(), &got) != nil || len(got.Candidates) != 3 || !got.Partial || got.Action != s.Action || got.Choice != s.Choice || !strings.Contains(b.String(), "new safety warning") || !strings.Contains(b.String(), "9007199254740993") || !strings.Contains(b.String(), "failed") {
			t.Fatal(b.String())
		}
		if conflict && (got.Action != "review_rules" || got.Choice != "") || !conflict && got.Candidates[0].Key != "T-5" {
			t.Fatal(got)
		}
		if s.Candidates[0].Key != "T-1" {
			t.Fatal("mutated inputs")
		}
	}
	var b bytes.Buffer
	if err := renderView("compact", "next", []byte(`{"tickets":[]}`), nil, &b); err != nil || b.String() != "{\"tickets\":[]}\n" {
		t.Fatal(b.String(), err)
	}
	b.Reset()
	if err := renderView("compact", "next", []byte(`{"candidates":[],"action":"wait","limited":true}`), nil, &b); err != nil || !strings.Contains(b.String(), `"limited":true`) {
		t.Fatal(b.String(), err)
	}
}
