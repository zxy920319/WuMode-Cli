package main

import (
	"strings"
	"testing"
)

func TestDeltaConsent(t *testing.T) {
	for _, s := range []string{
		`{"ticket_key":"OLD-17","viewed_content_id":"fake"}`,
		`{"ticket_key":"OLD-17","context_present":true}`,
		`{"ticket_key":"OLD-17","mode":"delta","baseline_id":"../../other"}`,
		`{"ticket_key":"OLD-17","mode":"delta","context_present":true,"context_present":false}`,
	} {
		if _, err := parsePackRequest(strings.NewReader(s)); err == nil {
			t.Fatal("unexpected baseline input")
		}
	}
	for _, s := range []string{
		`{"ticket_key":"OLD-17","mode":"full"}`,
		`{"ticket_key":"OLD-17","viewed_content_id":"` + strings.Repeat("a", 64) + `"}`,
	} {
		if _, err := parseContextOperation(strings.NewReader(s), "save"); err == nil {
			t.Fatal("saved without full confirmation")
		}
	}
	if !sessionlessCommand([]string{"context-baseline", "forget"}) || sessionlessCommand([]string{"context-baseline", "save"}) {
		t.Fatal("offline erasure only")
	}
	var out strings.Builder
	err := run([]string{"context-baseline", "forget"}, t.TempDir(), "", strings.NewReader(`{"baseline_id":"00000000-0000-4000-8000-000000000001"}`), &out)
	if err != packExit(8) || !strings.Contains(out.String(), "baseline_required") {
		t.Fatal("no offline erasure path", err)
	}
}
