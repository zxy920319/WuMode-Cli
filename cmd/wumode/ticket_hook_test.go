package main

import (
	"github.com/google/uuid"
	"testing"
)

func TestMissingHookCapabilityStopsBeforeRequest(t *testing.T) {
	var p profile
	var v ticketView
	for _, kind := range []string{"requirement_view", "delivery_gaps"} {
		if _, err := p.hookRead(capabilityResult{}, v, kind, roundInput{}); err == nil {
			t.Fatal("old service accepted", kind)
		}
	}
}

func TestRoundBoundToCurrentExecution(t *testing.T) {
	r := roundInput{Key: uuid.New(), Execution: uuid.New(), Snapshot: uuid.New(), Version: 4, Summary: "result"}
	var v ticketView
	v.State, v.Assigned, v.Execution, v.Snapshot, v.Version = "in_progress", true, &r.Execution, &r.Snapshot, 4
	if !r.matches(v) {
		t.Fatal("valid execution")
	}
	other := uuid.New()
	for _, change := range []func(*ticketView){
		func(v *ticketView) { v.Assigned = false }, func(v *ticketView) { v.State = "blocked" }, func(v *ticketView) { v.Execution = &other }, func(v *ticketView) { v.Snapshot = &other }, func(v *ticketView) { v.ContextChanged = true }, func(v *ticketView) { v.Version++ },
	} {
		copy := v
		change(&copy)
		if r.matches(copy) {
			t.Fatal("accepted stale event")
		}
	}
}
