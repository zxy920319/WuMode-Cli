package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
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
	emitWorkSamples(t, emit)
}

// Use the exact same synthetic inputs on both sides of a pull request.
// Include real rule handles, source references and JSON escaping in the cost.
func emitWorkSamples(t *testing.T, emit func(string, []byte)) {
	t.Helper()
	const budget = 64000
	const common = "Always check the record against the original before approving a replacement. Preserve the previous version and the signed review until the owner confirms receipt."
	makeTicket := func(key, goal string, noise int, overlap bool) pack.Result {
		t.Helper()
		in := pack.Input{TicketKey: key, Basis: pack.Basis{
			ProjectID: "demo", TicketID: key, State: "in_progress", RowVersion: 3,
			SnapshotID: "s1", FactsRevision: "verified",
		}}
		add := func(id, kind, object, authority, text string) {
			in.Blocks = append(in.Blocks, pack.Block{ID: id, Kind: kind, Text: text, Required: true,
				Authority: authority, Rank: len(in.Blocks), Refs: []pack.SourceRef{{
					Source: "hub", ObjectID: object, Version: "3", Locator: id,
				}}})
		}
		add("ticket", "ticket", key, "requirement", key+" · "+goal)
		add("ac/1", "acceptance", key, "requirement", "Verify "+key+" offline")
		add("ancestor/root/excluded", "out_of_scope", "root", "requirement", "Public release")
		body := "# Studio\n## Mosaics\nRetain grout.\n## Ceramics\nInspect kiln.\n"
		for i := 0; i < noise; i++ {
			body += fmt.Sprintf("## Almanac %d\n%s\n", i, strings.Repeat("Stellar ephemeris data. ", 60))
		}
		body += "## Amendment\n例外：未经确认不得覆盖原件。"
		add("spec/studio", "spec", "studio", "policy", body)
		if overlap {
			add("instruction/project", "instruction", "project", "policy", "Project\n\n"+common)
			add("spec/archive", "spec", "archive", "policy", "Archive\n\n"+common+"\n\nException for returns.")
		}
		r, err := pack.Compile(in, pack.Options{Purpose: "work", Mode: "full", Budget: budget})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// A separate cold read measures the cost of duplicate text across sources.
	// The rendered reference may vary, but neither source nor the exception may vanish.
	overlap, err := pack.RenderWork([]string{"DEMO-1"}, []pack.Result{makeTicket("DEMO-1", "Mosaics", 1, true)}, budget, pack.WorkReuse{Scope: "synthetic"})
	if err != nil || len(overlap.Tickets) != 1 {
		t.Fatal("invalid overlapping sources", err)
	}
	for _, required := range []string{common, "instruction/project", "spec/archive", "Exception for returns.", "Verify DEMO-1 offline"} {
		if !strings.Contains(overlap.Tickets[0].Text, required) {
			t.Fatal("missing", required)
		}
	}
	emit("work-overlap", wireJSON(overlap))
	for _, tc := range []struct {
		name         string
		noise, count int
	}{
		{"work", 1, 1}, {"work-noise", 10, 1}, {"work-pair", 10, 2},
	} {
		keys := []string{"DEMO-1", "DEMO-2"}[:tc.count]
		results := []pack.Result{makeTicket(keys[0], "Mosaics", tc.noise, false)}
		if tc.count == 2 {
			results = append(results, makeTicket(keys[1], "Ceramics", tc.noise, false))
		}
		opt := pack.WorkReuse{Scope: "synthetic"}
		for _, suffix := range []string{"", "-replay"} {
			view, err := pack.RenderWork(keys, results, budget, opt)
			if err != nil || len(view.Tickets) != len(keys) || view.RulesID == "" || view.RulesPresent != (suffix != "") {
				t.Fatalf("%s%s invalid view: %v", tc.name, suffix, err)
			}
			for i, ticket := range view.Tickets {
				text := ticket.Text
				for _, index := range ticket.Uses {
					text += "\n" + view.Shared[index-1]
				}
				if ticket.Key != keys[i] || !strings.Contains(text, "Verify "+keys[i]+" offline") || !strings.Contains(text, "Public release") ||
					strings.Contains(text, "ephemeris") || strings.Contains(text, "不得覆盖") != (suffix == "") ||
					strings.Contains(text, "grout") != (suffix == "" && i == 0) || strings.Contains(text, "kiln") != (suffix == "" && i == 1) {
					t.Fatalf("%s%s: lost a requirement or leaked unrelated text", tc.name, suffix)
				}
			}
			emit(tc.name+suffix, wireJSON(view))
			opt.Present = view.RulesID
		}
	}
}
