package main

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestVaultCommands(t *testing.T) {
	id := uuid.NewString()
	for _, test := range []struct {
		args  string
		input string
		valid bool
	}{
		{"status", "", true}, {"history " + id, "", true}, {"history " + id + " " + id, "", true},
		{"history", "", false}, {"pair", "", false}, {"control", `{"request_id":"` + id + `","object_id":"` + id + `","source":"stop"}`, true},
		{"dispatch", `{"request_id":"` + id + `","object_id":"` + id + `","ticket_id":"` + id + `","task":{"File":"hello.txt"}}`, true},
		{"dispatch", `{"kind":"vault_pair","request_id":"` + id + `"}`, false},
		{"control", `{"request_id":"` + id + `","object_id":"` + id + `","source":"delete"}`, false},
	} {
		_, err := vaultRequest(strings.Fields(test.args), strings.NewReader(test.input))
		if (err == nil) != test.valid {
			t.Error(test.args, err)
		}
	}
	for _, reason := range []string{"device_offline", "unsupported_action", "not_connected", "disconnected", "resource_unavailable", "target_mismatch"} {
		err := vaultProblem(409, strings.NewReader(`{"machine_code":"`+reason+`","prompt":"sensitive"}`))
		if !strings.Contains(err.Error(), reason) || strings.Contains(err.Error(), "sensitive") {
			t.Fatal("unsafe or unclear problem")
		}
	}
}
