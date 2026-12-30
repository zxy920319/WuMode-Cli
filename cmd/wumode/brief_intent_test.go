package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// A proposed change to an adopted rule must stay separate from the
// published exception, including in the compact view used by Skills.
func TestClarifyKeepsPublishedOverrideSeparateFromDraft(t *testing.T) {
	h := fixtureHub(t)
	who := readerIdentity{Project: h.project, Device: h.device, Session: h.session, Foundations: "available", Draft: "available"}
	const reason = "The owner approved an exception for archived reports"
	const proposal = "Include all reports"
	call := func(action string, in remote.Request) (remote.Response, error) {
		r := remote.Response{Device: h.device, Session: h.session}
		switch action + "/" + in.Kind {
		case "overview/":
			r.Context = wireJSON(summaryFields{"ID": h.project, "Name": "Reports", "Goal": "Count reports"})
		case "manage/foundations":
			rule := summaryFields{"scope": "project", "decision": "boundary", "value": "Only reviewed reports",
				"overridable": true, "override_reason": reason}
			source := summaryFields{"kind": "charter.inherited", "document_id": uuid.New(), "source_project": uuid.New(),
				"revision": 2, "adoption": 1, "fixed": true, "format": "structured", "guide": summaryFields{"rules": []any{rule}}}
			r.Context = wireJSON(summaryFields{"project_id": h.project, "project_revision": 1, "version": 1,
				"description": "Count reports", "status": "available", "sources": []any{source}})
		case "manage/foundation_draft":
			r.Context = wireJSON(draftView{Project: h.project, Version: 1, Locked: []string{},
				Items: map[string]draftAnswer{"boundary": {Text: proposal, Source: "suggestion", State: "pending"}}})
		default:
			t.Fatalf("unexpected request %s/%s", action, in.Kind)
		}
		return r, nil
	}
	b, err := loadCheckedBrief(who, "overview", "", "clarify", call)
	if err != nil {
		t.Fatal(err)
	}
	raw := wireJSON(b)
	var compact strings.Builder
	if err := compactBrief(raw, &compact); err != nil {
		t.Fatal(err)
	}
	for mode, data := range map[string]string{"json": string(raw), "compact": compact.String()} {
		var got struct {
			Verified struct {
				Guidance      struct{ Rules []briefRule }
				Clarification struct {
					Candidate   string
					Unpublished draftView
				}
			}
		}
		if err := json.Unmarshal([]byte(data), &got); err != nil {
			t.Fatal(err)
		}
		rules := got.Verified.Guidance.Rules
		if len(rules) != 1 || rules[0].Value != "Only reviewed reports" || !rules[0].Overridable || rules[0].OverrideReason != reason {
			t.Fatalf("%s lost published rule or override evidence: %+v", mode, rules)
		}
		c := got.Verified.Clarification
		if c.Candidate != "tradeoff" || c.Unpublished.Items["boundary"].Text != proposal || strings.Count(data, proposal) != 1 {
			t.Fatalf("%s repeated a resolved question or promoted a pending suggestion", mode)
		}
	}
}

func TestIntentOptions(t *testing.T) {
	for intent := range briefFocus {
		k, v, err := briefOptions([]string{"brief", "--intent", intent, "--ticket", "OLD-17"})
		if k != "OLD-17" || v != intent || err != nil {
			t.Fatal(intent)
		}
	}
	for _, args := range []string{"brief --ticket", "brief --intent auto", "brief --intent idea --intent debug", "brief --ticket OLD-17 --ticket OLD-17", "brief --ack OLD-17"} {
		if _, _, err := briefOptions(strings.Fields(args)); err == nil {
			t.Fatal(args)
		}
	}
}

func TestIntentBrief(t *testing.T) {
	for _, tc := range []string{"overview", "debug", "idea", "implement", "review", "retro", "conflict", "revoked", "legacy_hub", "switch", "drift", "task_change", "instruction_change", "spec", "spec_change", "private", "owner_required", "shared", "lag", "bad_ref"} {
		t.Run(tc, func(t *testing.T) {
			h := fixtureHub(t)
			h.workspace = uuid.MustParse("12ed59b4-40a4-4c87-88ea-145dda779dc7")
			spec := uuid.New()
			if tc == "spec" || tc == "spec_change" {
				var c map[string]any
				if err := json.Unmarshal(h.reply.Context, &c); err != nil {
					t.Fatal(err)
				}
				c["specs"] = []any{map[string]any{"id": spec, "revision": 3}}
				h.reply.Context = wireJSON(c)
			}
			h.reply.LatestProgress = "Reproduced with two reports."
			h.reply.Assigned = true
			if tc == "drift" {
				h.failure = "drift"
			}
			intent, key := tc, "OLD-17"
			if briefFocus[intent] == "" {
				intent = "debug"
			}
			if intent == "overview" || intent == "idea" {
				key = ""
			}
			views := 0
			call := func(action string, in remote.Request) (remote.Response, error) {
				r := remote.Response{Device: h.device, Session: h.session}
				if in.Key != uuid.Nil {
					t.Fatal("write")
				}
				switch action + "/" + in.Kind {
				case "status/", "context/":
					return h.call(action, in)
				case "overview/":
					r.Context = wireJSON(map[string]any{"ID": h.project, "Name": "Example", "Goal": "Count reports", "instruction_revision": "1"})
				case "manage/capabilities":
					ops := map[string]capabilityOperation{"board.overview": {Status: "available", Entry: "overview", Target: "project"}, "board.context": {Status: "available", Entry: "context", Target: "project"}}
					if tc != "legacy_hub" {
						ops["projects.foundations"] = capabilityOperation{Status: "available", Target: "project", Entry: "manage foundations"}
					}
					if tc == "owner_required" || tc == "revoked" && views > 0 {
						ops["projects.foundations"] = capabilityOperation{Status: "denied", Reason: "permission", Next: "check", Target: "project"}
					}
					r.Context = wireJSON(capabilityCatalog{Protocol: 1, Workspace: h.workspace, Project: h.project, Actor: h.actor, Operations: ops})
				case "manage/foundations":
					views++
					if (key == "" && in.Ticket != uuid.Nil) || (key != "" && in.Ticket != *h.reply.Ticket) {
						t.Fatal(in)
					}
					revision := 1
					if tc == "instruction_change" {
						revision++
					}
					mission := "Count the reports safely."
					if tc == "private" {
						mission = "Bearer sensitive-value"
					}
					guide := map[string]any{"mission": mission, "audience": "Editors", "rules": []any{map[string]string{"decision": "verification", "scope": "project", "value": "Count files once", "exception": "Exclude test fixtures"}}, "objective": map[string]any{"outcome": "Fewer incorrect counts", "phase": "Pilot", "contributions": []any{map[string]any{"subsystem": "counter", "change": "Check duplicates", "measure": "Rejected duplicates", "baseline": 0, "target": 2, "evidence": "TestCounts"}}}}
					src := map[string]any{"kind": "instruction", "document_id": h.project, "source_project": h.project, "revision": revision, "format": "structured", "guide": guide}
					data := map[string]any{"project_id": h.project, "version": 1, "project_revision": 3, "description": "Count reports", "status": "available", "sources": []any{src}, "draft": "sensitive-value"}
					if key != "" {
						data["ticket"] = map[string]any{"ticket_id": in.Ticket, "source_ticket_id": in.Ticket, "comparison": "clarify_contribution", "task_version": 2}
					}
					if tc == "spec" || tc == "spec_change" {
						revision := 3
						if tc == "spec_change" {
							revision++
						}
						data["sources"] = []any{src, map[string]any{"kind": "spec", "source_project": h.project, "document_id": spec, "revision": revision}}
					}
					if tc == "task_change" {
						data["ticket"].(map[string]any)["task_version"] = 3
					}
					if tc == "switch" {
						data["project_id"] = uuid.New()
					}
					if tc == "conflict" {
						data["status"] = "conflict"
						data["conflicts"] = []any{map[string]any{"decision": "release", "scope": "web", "sources": []int{0, 0}}}
					}
					if tc == "shared" || tc == "bad_ref" {
						data["shared_charter"] = map[string]string{"status": "verified", "document_id": charterID, "commit": strings.Repeat("a", 40), "markdown": "sensitive-value"}
						if tc == "bad_ref" {
							data["shared_charter"].(map[string]string)["status"] = "not_visible"
						}
						data["sources"] = []any{src, map[string]any{"kind": "charter.inherited", "document_id": uuid.New(), "source_project": uuid.New(), "revision": 2, "adoption": 1, "spaces": []string{"wumode"}, "fixed": true}}
					}
					if tc == "lag" {
						data["shared_charter"] = map[string]string{"status": "index_changed"}
					}
					r.Context = wireJSON(data)
				default:
					t.Fatalf("unexpected call %s %s", action, in.Kind)
				}
				return r, nil
			}
			b, err := readBriefIntent(h.project, projectAccess{}, key, intent, call)
			switch tc {
			case "switch", "drift", "task_change", "instruction_change", "spec_change", "revoked", "owner_required", "bad_ref":
				if err == nil || b.Verified != nil {
					t.Fatal("stale response", b)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(b)
			text := string(raw)
			if tc == "shared" {
				var preview strings.Builder
				if compactBrief(raw, &preview) != nil {
					t.Fatal("compact")
				}
				for _, want := range []string{charterID, strings.Repeat("a", 40), `"spaces":["wumode"]`, `"fixed":true`} {
					if !strings.Contains(preview.String(), want) || !strings.Contains(text, want) {
						t.Fatal(want)
					}
				}
			}
			if tc == "lag" && (!strings.Contains(text, "memory local-charter") || strings.Contains(text, charterID)) {
				t.Fatal(text)
			}
			if strings.Contains(text, "sensitive-value") {
				t.Fatal("private content")
			}
			if tc == "legacy_hub" {
				if views != 0 || !strings.Contains(text, "Guidance unknown") {
					t.Fatal(text)
				}
				return
			}
			if views != 1 || !strings.Contains(text, "TestCounts") || !strings.Contains(text, `"baseline":0`) {
				t.Fatal(text)
			}
			if key != "" && (b.Verified["owner"] != "caller" || b.Reported == "" || !strings.Contains(text, "Check blockers")) {
				t.Fatal(text)
			}
			if tc == "conflict" && !strings.Contains(text, "release") {
				t.Fatal(text)
			}
			if tc == "overview" && strings.Contains(text, "Exclude test fixtures") || tc == "debug" && !strings.Contains(text, "Exclude test fixtures") {
				t.Fatal(text)
			}
			if tc == "implement" {
				measureRead(t, "brief", "brief", raw)
			}
			if tc == intent {
				t.Logf("BRIEF_SAMPLE %s %s", intent, text)
				if os.Getenv("WUMODE_TEST_BRIEF_PAIRS") == "1" {
					// Alternate order. Each arm uses the same fixed project and ticket.
					for i := 0; i < 6; i++ {
						for j := 0; j < 2; j++ {
							mode := ""
							if (i+j)%2 == 1 {
								mode = intent
							}
							// Batch fast projections to avoid sub-tick Windows measurements.
							var encoded []byte
							const repeats = 100
							started := time.Now()
							for range repeats {
								h.reads, views = 0, 0
								reply, e := readBriefIntent(h.project, projectAccess{}, key, mode, call)
								if e != nil {
									t.Fatal(e)
								}
								encoded, err = json.Marshal(reply)
								if err != nil {
									t.Fatal(err)
								}
							}
							elapsed := time.Since(started) / repeats
							if strings.Contains(string(encoded), "sensitive-value") {
								t.Fatal("unsafe fixture")
							}
							t.Logf("PAIR_SAMPLE %s %t %d %s", intent, mode != "", elapsed.Nanoseconds(), encoded)
						}
					}
				}
			}
		})
	}
}
