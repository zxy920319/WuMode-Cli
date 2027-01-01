package contextpack

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTaskSignals(t *testing.T) {
	req := func(id, kind, text string) Block {
		return Block{ID: id, Kind: kind, Text: text, Authority: "requirement"}
	}
	code := req("ticket", "ticket", "修复 CLI")
	for _, tc := range []struct {
		name   string
		blocks []Block
		want   workTopic
	}{
		{"unknown", []Block{req("ticket", "ticket", "follow up")}, allTopics},
		{"plain", []Block{code, req("excluded", "out_of_scope", "上线"), {ID: "facts/state", Text: "unknown=deployment"}, {Kind: "dependency", Text: "Memory index previously delivered"}}, 0},
		{"exception", []Block{code, req("excluded", "out_of_scope", "部署，除非收到批准")}, allTopics},
		{"ambiguous ancestor", []Block{req("ticket", "ticket", "follow up"), req("ancestor/p/scope", "scope", "部署")}, allTopics},
		{"sibling", []Block{code, req("ancestor/p/goal", "goal", "最终计量与复盘；不得虚报")}, 0},
		{"parent", []Block{code, req("ancestor/p/ac/2", "acceptance", "每个子任务必须复盘")}, retrospective},
		{"late", []Block{code, req("ac/end", "acceptance", "末尾更正，执行前复核部署与 Memory")}, rollout | memoryWork},
		{"evidence", []Block{code, {Kind: "progress", Text: "更正，改为核对部署版本"}}, rollout},
		{"mixed", []Block{code, req("scope", "scope", "M7 baseline, telemetry and e2e; design roadmap")}, milestone | metering | measurement | systemTest | planning},
		{"explicit", []Block{code, req("scope", "scope", "先读完整规则")}, allTopics},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := taskTopics(tc.blocks); got != tc.want {
				t.Fatalf("got %x want %x", got, tc.want)
			}
		})
	}
}

func TestStructuredTopicsCanOnlyAddRules(t *testing.T) {
	in := fixture()
	in.Basis.FactsRevision = "checked"
	in.IncludeWorkTopics("deployment", "internal-label-never-emit", "复盘")
	r, err := Compile(in, Options{Purpose: "work", Mode: "full"})
	if err != nil || r.workTopics != rollout|retrospective {
		t.Fatal(err, r.workTopics)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "internal-label-never-emit") {
		t.Fatal("tag leaked")
	}
	in.RequireFullWorkRules()
	if in.workTopics != allTopics {
		t.Fatal("unknown classification")
	}
}

func TestReviewedSelectionAndBatchReuse(t *testing.T) {
	const text = "always A\nroll out B\ntranslation C\nalways D\nprocedure E\nnever skip consent F"
	key := fingerprint(text)
	reviewedBooks[key] = ruleBook{"instruction", "hub", "1", []passage{{2, 3, rollout}, {5, 5, memoryWork}}}
	t.Cleanup(func() { delete(reviewedBooks, key) })
	result := func(id, title string) Result {
		r := workFixture(t, id, "1")
		for i, b := range r.selected {
			if b.Kind == "instruction" {
				r.selected[i].Text = text
			}
		}
		r.selected = append(r.selected, Block{ID: "goal", Kind: "goal", Text: title, Authority: "requirement"})
		return r
	}
	code, release, mem := result("a", "Fix CLI"), result("b", "Deploy"), result("c", "Memory maintenance")
	render := func(u WorkReuse, rs ...Result) WorkView {
		t.Helper()
		keys := []string{"A", "B", "C"}
		v, e := RenderWork(keys[:len(rs)], rs, 12000, u)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	u := WorkReuse{Scope: "one"}
	v := render(u, code, release, mem)
	if v.Expand == "" || v.RulesID == "" {
		t.Fatal("missing recovery or digest")
	}
	wire, _ := json.Marshal(v)
	for _, s := range []string{"always A", "always D", "roll out B", "translation C", "procedure E", "never skip consent F"} {
		if strings.Count(string(wire), s) != 1 {
			t.Fatalf("not shared exactly once: %s", s)
		}
	}
	for i, item := range v.Tickets {
		s := item.Text
		for _, j := range item.Uses {
			s += " " + v.Shared[j-1]
		}
		if !strings.Contains(s, "never skip consent F") || strings.Contains(s, "roll out B") != (i == 1) || strings.Contains(s, "translation C") != (i == 1) || strings.Contains(s, "procedure E") != (i == 2) {
			t.Fatal(i, s)
		}
	}
	saved := WorkReuse{Scope: "one", Present: v.RulesID}
	warm := render(saved, code, release, mem)
	if !warm.RulesPresent || warm.Expand != "" || strings.Contains(strings.Join(warm.Shared, " "), "always A") || !strings.Contains(warm.Tickets[0].Text, "local requirement") {
		t.Fatal(warm)
	}
	if render(saved, code, mem, release).RulesPresent {
		t.Fatal("wrong projection reused")
	}
	single := render(u, code)
	if strings.Contains(single.Tickets[0].Text, "roll out B") {
		t.Fatal(single)
	}
	saved.Present = single.RulesID
	changed := render(saved, result("a", "Fix CLI and deploy"))
	if changed.RulesPresent || !strings.Contains(changed.Tickets[0].Text, "roll out B") {
		t.Fatal("same source but changed task")
	}
	for _, v := range []WorkView{render(WorkReuse{Full: true, Present: single.RulesID}, code), render(u, result("z", "unclear"))} {
		if v.Expand != "" || v.RulesPresent || !strings.Contains(v.Tickets[0].Text, "procedure E") {
			t.Fatal("missing full recovery")
		}
	}
	changedDoc := result("b", "Fix CLI")
	for i, b := range changedDoc.selected {
		if b.Kind == "instruction" {
			changedDoc.selected[i].Text += "\nMUST NOT proceed"
		}
	}
	got := render(saved, changedDoc)
	if got.RulesPresent || !strings.Contains(got.Tickets[0].Text, "procedure E") || !strings.Contains(got.Tickets[0].Text, "MUST NOT proceed") {
		t.Fatal("unreviewed publication filtered")
	}
	if _, err := RenderWork([]string{"A", "B"}, []Result{code, changedDoc}, 12000, u); err == nil || err.Error() != "source_conflict" {
		t.Fatal("conflict hidden by projection")
	}
	for _, b := range code.selected {
		if b.Kind == "instruction" && b.Text != text {
			t.Fatal("mutated canonical selection")
		}
	}
}

func TestReviewedCatalog(t *testing.T) {
	for hash, b := range reviewedBooks {
		if len(hash) != 64 || len(b.optional) == 0 {
			t.Fatal("invalid catalogue")
		}
		prev := 0
		for _, p := range b.optional {
			if p.first <= prev || p.first > p.last || p.on == 0 {
				t.Fatal("invalid range")
			}
			prev = p.last
		}
		raw := strings.Repeat("default\n", prev+1)
		if got := b.project(Block{Text: raw}, allTopics, []workTopic{allTopics}); len(got) != 1 || got[0].Text != strings.TrimSpace(raw) {
			t.Fatal("full recovery")
		}
	}
}
