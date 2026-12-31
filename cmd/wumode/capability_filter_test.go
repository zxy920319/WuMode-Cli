package main

import (
	"github.com/google/uuid"
	"reflect"
	"testing"
)

func TestSelectCapabilities(t *testing.T) {
	c := capabilityResult{Session: uuid.New(), Device: uuid.New(), Context: capabilityCatalog{Actor: uuid.New(), Project: uuid.New(), Workspace: uuid.New(), Protocol: 1, Operations: map[string]capabilityOperation{
		"board.task":               {Status: "denied", Reason: "revoked", Next: "ask owner"},
		"board.context-facts":      {Status: "conditional", Entry: "context-facts"},
		"assistant.take":           {Status: "conditional", Reason: "device_lease", Next: "instance only"},
		"calendar.personal.create": {Status: "owner_required", Next: "Web"},
		"board.history":            {Status: "available", Entry: "history"},
	}}}
	s := selectCapabilities(c, []string{"board.task", "board.context-facts", "assistant.take", "calendar.personal.create", "unknown.op"})
	if len(s.Context.Operations) != 4 || s.Context.Operations["board.task"].Status != "denied" || s.NonCLI["board.context-facts"] != "internal" || s.NonCLI["assistant.take"] != "device_lease" || !reflect.DeepEqual(s.Unknown, []string{"unknown.op"}) {
		t.Fatal(s)
	}
	for k, op := range s.Context.Operations {
		if op != c.Context.Operations[k] {
			t.Fatal(k)
		}
	}
	s.Context.Operations = c.Context.Operations
	if !reflect.DeepEqual(s.capabilityResult, c) {
		t.Fatal("identity changed")
	}
}
