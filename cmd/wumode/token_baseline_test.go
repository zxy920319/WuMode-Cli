package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// scripts/token_baseline.py reads only the marked JSON lines from this test.
// Fixed synthetic inputs keep credentials, real sessions and Hub I/O out of the run.
func TestTokenSamples(t *testing.T) {
	project := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	workspace := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	session := uuid.MustParse("33333333-3333-4333-8333-333333333333")
	device := uuid.MustParse("44444444-4444-4444-8444-444444444444")
	actor := uuid.MustParse("55555555-5555-4555-8555-555555555555")
	operations := map[string]capabilityOperation{
		"board.overview": {Target: "project", Status: "available", Entry: "overview"},
		"board.context":  {Target: "project", Status: "conditional", Entry: "context", Reason: "check_target", Next: "Check the ticket version."},
		"access.approve": {Target: "workspace", Status: "owner_required", Reason: "owner_only", Next: "Ask the owner."},
	}
	status := remote.Response{Session: session, Device: device}
	catalog, err := validateCatalog(func(action string, req remote.Request) (remote.Response, error) {
		if action != "manage" || req.Kind != "capabilities" || req.Key != uuid.Nil {
			t.Fatal("expected read-only discovery")
		}
		reply := status
		reply.Context = wireJSON(capabilityCatalog{Protocol: 1, Project: project, Workspace: workspace, Actor: actor, Operations: operations})
		return reply, nil
	}, project, status, workspace)
	if err != nil {
		t.Fatal(err)
	}
	emit := func(name string, raw []byte) {
		t.Helper()
		if !json.Valid(raw) {
			t.Fatalf("%s: invalid JSON", name)
		}
		if testing.Verbose() {
			fmt.Printf("TOKEN_SAMPLE %s %s\n", name, bytes.TrimSpace(raw))
		}
	}
	emit("capabilities", wireJSON(capabilityResult{Session: session, Device: device, Context: catalog}))
	var out bytes.Buffer
	if capabilityFailure(&out, "credential_inactive") == nil {
		t.Fatal("inactive credential accepted")
	}
	emit("denied", out.Bytes())

	next, err := summarizeNext(project, json.RawMessage(`{"tasks":[
		{"id":"a","key":"DEMO-1","title":"已归档","archived":true,"state":"todo","version":1},
		{"id":"b","key":"DEMO-2","title":"检查导出文件","state":"blocked","version":3},
		{"id":"c","key":"DEMO-3","title":"Verify report","state":"todo","version":2}
	]}`))
	if err != nil || len(next.Tickets) != 2 || next.Tickets[0].Key != "DEMO-3" {
		t.Fatal("unexpected ticket selection", err)
	}
	emit("next", wireJSON(next))

	input := pack.Input{
		TicketKey: "DEMO-2",
		Basis:     pack.Basis{ProjectID: project.String(), TicketID: "b", SnapshotID: "s1", State: "blocked", RowVersion: 3},
		Blocks: []pack.Block{{
			ID: "ticket", Kind: "note", Authority: "reported", Required: true, Text: "导出尚未验证。",
			Refs: []pack.SourceRef{{Source: "hub", ObjectID: "b", Version: "3", Locator: "ticket"}},
		}},
	}
	for _, name := range []string{"preview", "conflict"} {
		if name == "conflict" {
			input.UnknownWrite = true
			input.Conflicts = []pack.Gap{{Kind: "version", Reason: "source_changed"}}
			input.Missing = []pack.Gap{{Kind: "evidence", Reason: "unavailable"}}
		}
		out.Reset()
		result, err := pack.Compile(input, pack.Options{Mode: "preview"})
		if err != nil {
			t.Fatal(err)
		}
		exit := writePack(&out, result, nil)
		if name == "conflict" && exit != packExit(7) || name == "preview" && exit != nil {
			t.Fatalf("%s: unexpected exit %v", name, exit)
		}
		emit(name, out.Bytes())
	}
}
