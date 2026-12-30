package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDoctorAgentSelection(t *testing.T) {
	for _, action := range []string{"default", "codex", "disable", "revoke", "allow_day", "shell"} {
		q, err := deckInput("agent select", strings.NewReader(`{"revision":7,"request_id":"443fc98f-4d08-4101-9082-4e207aa12bd4","action":"`+action+`"}`))
		if action == "allow_day" || action == "shell" {
			if err == nil {
				t.Fatal("accepted escalation")
			}
			continue
		}
		if err != nil || q.Repair == nil || q.Repair.Action != action || *q.Repair.Revision != 7 || q.Action != "repair_select" {
			t.Fatal(q, err)
		}
		b, _ := json.Marshal(q)
		if !strings.Contains(string(b), `"request_id":[`) {
			t.Fatal("bad wire")
		}
	}
	q, _ := deckInput("agent status", nil)
	if q.Action != "repair_agent" || q.Repair != nil {
		t.Fatal(q)
	}
}
