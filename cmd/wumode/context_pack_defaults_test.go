package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func defaultPackRequest(t *testing.T, fields string) packRequest {
	t.Helper()
	req, err := parsePackRequest(strings.NewReader(`{"ticket_key":"OLD-17"` + fields + `}`))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestPackDefaults(t *testing.T) {
	for _, tc := range []struct {
		fields, mode string
		units        int
		binding      any
	}{
		{"", "preview", 32000, "project-charter"},
		{`,"mode":"full"`, "full", 64000, "project-charter"},
		{`,"mode":"full","include_shared":false,"budget_units":512`, "full", 512, false},
		{`,"mode":"full","include_shared":true,"budget_units":32000`, "full", 32000, true},
		{`,"mode":"full","memory":"off"`, "full", 64000, false},
		{`,"mode":"delta","context_present":true`, "delta", 32000, "project-charter"},
		{`,"mode":"pointer"`, "pointer", 32000, "project-charter"},
	} {
		req := defaultPackRequest(t, tc.fields)
		if req.Budget != tc.units || req.Mode != tc.mode || req.sharedBinding() != tc.binding {
			t.Fatal(tc.fields, req)
		}
	}
	for _, raw := range []string{`{"ticket_key":"OLD-17","mode":"full","budget_units":0}`, `{"ticket_key":"OLD-17","include_shared":null}`, `{"ticket_key":"OLD-17","auto_charter":true}`} {
		if _, err := parsePackRequest(strings.NewReader(raw)); err == nil {
			t.Fatal("invalid override accepted")
		}
	}
	save, err := parseContextOperation(strings.NewReader(`{"ticket_key":"OLD-17","mode":"full","viewed_content_id":"`+strings.Repeat("a", 64)+`"}`), "save")
	if err != nil || save.Budget != 64000 || !save.AutoCharter || save.Shared {
		t.Fatal("inconsistent save defaults", err)
	}
}

func TestPackDefaultsLargeCharter(t *testing.T) {
	body := strings.Repeat("合成要求。", 6600)
	principle := map[string]any{"space_id": "wumode", "document_id": uuid.NewString(), "revision": 1, "body": body, "body_sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
	for _, tc := range []struct{ fields, err string }{
		{"", ""},
		{`,"mode":"full"`, ""},
		{`,"mode":"full","budget_units":32000`, "budget_required"},
		{`,"mode":"full","include_shared":false`, "required_unavailable"},
		{`,"mode":"full","memory":"off"`, "required_unavailable"},
		{`,"mode":"pointer"`, ""},
	} {
		p := pilotFixture(t)
		p.lab.charter = true
		req := defaultPackRequest(t, tc.fields)
		call := func(action string, q remote.Request) (remote.Response, error) {
			out, err := p.call(action, q)
			if action == "context" {
				var fields map[string]any
				if err := json.Unmarshal(out.Context, &fields); err != nil {
					t.Fatal(err)
				}
				principle["source_project"] = p.project
				fields["space_principles"] = []any{principle}
				fields["rule_basis"] = map[string]any{"project_id": p.project, "version": 1, "status": "available", "sources": []any{map[string]any{"kind": "charter.inherited", "source_project": p.project, "document_id": principle["document_id"], "revision": 1, "sha256": principle["body_sha256"], "spaces": []string{"wumode"}}}}
				out.Context = wireJSON(fields)
			}
			return out, err
		}
		res, err := readPack(req, p.project, projectAccess{}, call, p.memory)
		if tc.err != "" {
			if err == nil || packFailure(err).Code != tc.err || res.Payload != nil {
				t.Fatal(tc.fields, err)
			}
			continue
		}
		if err != nil || res.Mode != req.Mode || res.Metering.Budget != req.Budget {
			t.Fatal(tc.fields, err)
		}
		if strings.Contains(string(wireJSON(res.Payload)), body) != (req.Mode == "full") {
			t.Fatal("wrong level of detail")
		}
		if (p.lab.opened == 0) != (req.Mode == "pointer") {
			t.Fatal("wrong Memory read scope")
		}
	}
}

func charterFixture(t *testing.T, v *packView) pack.Input {
	t.Helper()
	ref := uuid.NewString()
	var data map[string]any
	if err := json.Unmarshal(wireJSON(v), &data); err != nil {
		t.Fatal(err)
	}
	data["space_principles"] = []any{map[string]any{"document_id": ref, "space_id": "wumode", "revision": 2, "body": "abc", "body_sha256": v.Instruction.SHA}}
	if err := json.Unmarshal(wireJSON(data), v); err != nil {
		t.Fatal(err)
	}
	return pack.Input{Blocks: []pack.Block{{ID: "charter/" + ref, Kind: "reference"}}, Missing: []pack.Gap{{Kind: "charter", Reason: "not_loaded"}}}
}

func TestPackDefaultsProjectCharter(t *testing.T) {
	for _, mode := range []string{"preview", "full"} {
		for _, scenario := range []string{"automatic", "shared", "explicit-false", "memory-off", "no-charter", "charter-only", "legacy", "revoked", "denied", "charter-missing", "charter-denied", "lost-membership", "active-drift"} {
			t.Run(mode+"/"+scenario, func(t *testing.T) {
				lab, r, v := memoryLab(t)
				lab.scenario = scenario
				options := `,"mode":"` + mode + `"`
				if scenario != "charter-only" && scenario != "legacy" {
					options += `,"topics":["Waza"]`
				}
				switch scenario {
				case "explicit-false":
					options += `,"include_shared":false`
				case "memory-off":
					options += `,"memory":"off"`
				case "shared":
					options += `,"include_shared":true`
					lab.shared = true
				case "denied":
					r.identity.Memory = false
				}
				req := defaultPackRequest(t, options)
				var in pack.Input
				if scenario != "no-charter" {
					in = charterFixture(t, &v)
				}
				lab.charter = scenario != "explicit-false" && scenario != "memory-off" && scenario != "no-charter"
				pub := lab.hit("note:shared", 1, "private-canary")
				pub.Origin = memoryOrigin{Scope: "space", Space: "wumode"}
				own := lab.hit("note:ticket", 3, "local-topic")
				lab.lists["Waza"] = []memoryHit{pub, own}
				err := r.knowledge(req, v, &in)
				if scenario == "active-drift" {
					if err == nil || packFailure(err).Code != "source_changed" || in.Basis.MemorySnapshot != "" {
						t.Fatal("drift accepted")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				raw := string(wireJSON(in))
				success := slices.Contains([]string{"automatic", "shared", "charter-only"}, scenario) || scenario == "legacy" && mode == "preview"
				if strings.Contains(raw, charterID) != success || strings.Contains(raw, "verified principles") != (success && mode == "full") {
					t.Fatal("wrong charter projection")
				}
				if strings.Contains(raw, "private-canary") != lab.shared || slices.Contains(lab.expanded, pub.Chunk) != lab.shared {
					t.Fatal("shared search widened")
				}
				if success && (len(in.Missing) != 0 || lab.checks != 2 || lab.heads != 2 || len(lab.documents) != 1) {
					t.Fatal("unchecked read", in.Missing)
				}
				if scenario == "automatic" && !strings.Contains(raw, "local-topic") {
					t.Fatal("project evidence lost")
				}
				if scenario == "charter-only" && len(lab.queries) != 0 {
					t.Fatal("unnecessary search")
				}
				if scenario == "legacy" && mode == "preview" && !slices.Equal(lab.queries, []string{charterID}) {
					t.Fatal("legacy snapshot discovery")
				}
				if scenario == "no-charter" && len(lab.documents) != 0 {
					t.Fatal("unrelated charter read")
				}
				if (scenario == "memory-off" || scenario == "denied") && lab.opened != 0 {
					t.Fatal("opened without authority")
				}
				if !success && scenario != "no-charter" && len(in.Missing) == 0 {
					t.Fatal("unsafe full allowed")
				}
				if scenario == "charter-denied" && len(lab.documents) != 1 {
					t.Fatal("retried denied read")
				}
				if slices.Contains([]string{"revoked", "lost-membership", "charter-denied", "denied", "charter-missing"}, scenario) && (in.Basis.MemorySnapshot != "" || strings.Contains(raw, "local-topic")) {
					t.Fatal("partial source escaped")
				}
			})
		}
	}
}
