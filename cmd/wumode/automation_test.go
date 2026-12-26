package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAutomationRequest(t *testing.T) {
	id := uuid.NewString()
	for _, tc := range []struct{ command, input, want string }{
		{"discover", "", "{\"action\":\"discover\"}"},
		{"admin impact", `{"id":"waza"}`, `{"action":"admin","admin":{"id":"waza","kind":"impact"}}`},
		{"admin runs", `{"ticket_id":"ticket","offset":25}`, `{"action":"admin","admin":{"kind":"runs","offset":25,"ticket_id":"ticket"}}`},
		{"admin run", `{"request":{"action":"pause","cursor":12}}`, `{"action":"admin","admin":{"kind":"run","request":{"action":"pause","cursor":12}}}`},
		{"reconcile", `{"request_id":"` + id + `"}`, `{"action":"reconcile"}`},
	} {
		req, err := automationRequest(strings.Fields(tc.command), strings.NewReader(tc.input))
		if err != nil || req.Kind != "automation" || string(req.Task) != tc.want || (tc.command == "reconcile" && req.Key.String() != id) {
			t.Fatalf("%s: %+v %v", tc.command, req, err)
		}
	}
	for _, raw := range []string{"null", "[]", "{}{}", `{"Action":"invoke"}`, `{"project_id":"other"}`, `{"request_id":"bad"}`, `{"session_id":"other"}`, strings.Repeat(" ", 65537)} {
		if _, err := automationRequest([]string{"discover"}, strings.NewReader(raw)); err == nil {
			t.Fatal("accepted invalid request")
		}
	}
	var r struct{ Admin struct{ Version int64 } }
	req, err := automationRequest([]string{"admin", "publish"}, strings.NewReader(`{"version":9007199254740993}`))
	if err != nil || json.Unmarshal(req.Task, &r) != nil || r.Admin.Version != 9007199254740993 {
		t.Fatal("version precision lost")
	}
}
