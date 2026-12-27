package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func recallFixture(t *testing.T) (packReader, packView, remote.Response) {
	t.Helper()
	h := fixtureHub(t)
	var v packView
	if err := json.Unmarshal(h.reply.Context, &v); err != nil {
		t.Fatal(err)
	}
	r := packReader{identity: readerIdentity{Project: h.project, Device: h.device, Session: h.session, Memory: true, GetIdea: true, VersionIdea: true, Evidence: true}, call: h.call}
	h.reply.Device, h.reply.Session = h.device, h.session
	return r, v, h.reply
}
func TestPackA08A09(t *testing.T) {
	r, v, initial := recallFixture(t)
	rows := make([]linkedIdea, 5)
	for j := range rows {
		rows[j] = linkedIdea{ID: uuid.New(), Title: "brief", Linked: 1, Version: 1, Status: "Active"}
	}
	rows[0].Truncated = true
	rows[1].Status = "Archived"
	rows[1].Title = "private-archive"
	rows[2].Sections = map[string][]string{"insights": {"dissent · needs review", "suggestion · tests"}}
	rows[4].Version = 3
	next := 4
	v.Ideas = &ideaPage{Items: rows[:4], Next: &next}
	calls, details := 0, 0
	r.call = func(action string, q remote.Request) (remote.Response, error) {
		res := initial
		switch action + "/" + q.Kind {
		case "context/":
			calls++
			if q.Offset != 4 || q.Snapshot != *initial.Snapshot || q.Ticket != *initial.Ticket {
				t.Fatal("unbound pagination")
			}
			page := v
			page.Ideas = &ideaPage{Items: rows[4:]}
			res.Context = wireJSON(page)
		case "manage/idea_get", "manage/idea_version":
			details++
			d := ideaDetail{Status: "Active", ID: q.Object, Version: 1, Original: "恢复动机"}
			if q.Object == rows[4].ID {
				if q.Kind == "idea_get" {
					d.Version = 3
					d.Context = []ideaNote{{Kind: "decision", Text: "新决定", Version: 2, Corrects: 1, Attribution: "user", Source: "fixture"}, {Kind: "suggestion", Text: "未批准", Version: 3, Attribution: "AI"}}
					d.Last = &ideaNote{Kind: "withdraw", Corrects: 1}
				} else if q.ExactRevision == 1 {
					d.Context = []ideaNote{{Kind: "decision", Text: "hidden-before", Version: 1}}
				} else {
					t.Fatal(q)
				}
			} else if q.Object != rows[0].ID {
				t.Fatal(q)
			}
			res.Context = wireJSON(d)
			res.Version, res.ContentVersion = d.Version, d.Version
		default:
			t.Fatal("unexpected read or write", action, q.Kind)
		}
		return res, nil
	}
	var in pack.Input
	if err := r.recall(packRequest{Memory: "off"}, initial, v, &in); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || details != 3 || len(in.Basis.IdeaVersions) != 5 || len(in.Conflicts) != 1 || len(in.Blocks[4].Refs) != 2 {
		t.Fatal(calls, details, in)
	}
	raw := string(wireJSON(in))
	for _, s := range []string{"恢复动机", "新决定", "更正 v1", "AI 建议", "已撤回", "已归档", "建议，未确认"} {
		if !strings.Contains(raw, s) {
			t.Fatal(s)
		}
	}
	if strings.Contains(raw, "hidden-before") || strings.Contains(raw, "private-archive") {
		t.Fatal("restored archived or withdrawn content")
	}
	r.identity.GetIdea = false
	r.identity.VersionIdea = false
	var restricted pack.Input
	if err := r.recall(packRequest{Memory: "off"}, initial, v, &restricted); err != nil || details != 3 || !strings.Contains(string(wireJSON(restricted)), "unverified") {
		t.Fatal(err)
	}
}

func TestPackIdeaLimitsAndDrift(t *testing.T) {
	for _, test := range []string{"loop", "cap", "drift", "revoke", "identity", "version"} {
		t.Run(test, func(t *testing.T) {
			r, v, initial := recallFixture(t)
			page := func(i int) *ideaPage {
				n := i + 1
				if test == "loop" {
					n = i
				}
				return &ideaPage{Next: &n, Items: []linkedIdea{{ID: uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", n+1)), Status: "Active", Version: 1, Linked: 1, Truncated: true}}}
			}
			v.Ideas = page(0)
			counts := map[int]int{}
			details := 0
			r.call = func(action string, q remote.Request) (remote.Response, error) {
				res := initial
				if action == "context" {
					counts[q.Offset]++
					vv := v
					vv.Ideas = page(q.Offset)
					if test == "drift" && counts[q.Offset] > 1 {
						vv.Ideas.Items[0].Version++
					}
					res.Context = wireJSON(vv)
				} else if action == "manage" && q.Kind == "idea_get" {
					details++
					if test == "identity" {
						res.Session = uuid.New()
					}
					if test == "revoke" {
						return res, coreHTTPError(403)
					}
					res.ContentVersion, res.Version = 1, 1
					if test == "version" {
						res.ContentVersion++
					}
					res.Context = wireJSON(ideaDetail{ID: q.Object, Version: 1, Status: "Active"})
				} else {
					t.Fatal(action, q.Kind)
				}
				return res, nil
			}
			var in pack.Input
			err := r.recall(packRequest{Memory: "off"}, initial, v, &in)
			if test == "cap" {
				if err != nil || len(counts) != 7 || details != 4 || !strings.Contains(string(wireJSON(in)), "continue_context_offset_8") {
					t.Fatal(err, len(counts), details)
				}
			} else if err == nil {
				t.Fatal("unsafe read accepted")
			}
		})
	}
}

func TestPackEvidenceOnlyCurrentUserExcerpt(t *testing.T) {
	r, v, initial := recallFixture(t)
	id := uuid.New()
	v.Ideas = &ideaPage{Items: []linkedIdea{{ID: id, Status: "Active", Version: 2, Linked: 2}}}
	for _, assessment := range []string{"correction", "unverified", "superseded", "withdrawn"} {
		response := wireJSON(map[string]any{"mode": "authorized_snapshot", "items": []any{map[string]any{"id": uuid.New(), "idea_id": id, "idea_version": 2, "speaker": "user", "availability": "available", "assessment": assessment, "snapshot": map[string]string{"text": "approved-quote", "status": "correction"}}}})
		r.call = func(action string, q remote.Request) (remote.Response, error) {
			if action != "manage" || q.Kind != "idea_evidence" || q.Object != *initial.Ticket {
				t.Fatal(action, q.Kind)
			}
			out := initial
			out.Context = response
			return out, nil
		}
		var in pack.Input
		if err := r.recall(packRequest{Memory: "off", Topics: []string{"原话"}}, initial, v, &in); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(wireJSON(in)), "approved-quote") != (assessment == "correction") {
			t.Fatal(assessment)
		}
	}
}
