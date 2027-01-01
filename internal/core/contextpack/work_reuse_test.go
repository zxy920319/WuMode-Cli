package contextpack

import (
	"slices"
	"strings"
	"testing"
)

func TestWorkVerifiedDefinitions(t *testing.T) {
	r := workFixture(t, "a", "1")
	add := func(id, kind, object, value string) {
		b := sample(id, value, true)
		b.Kind, b.Authority, b.Refs[0].ObjectID = kind, "requirement", object
		r.selected = append(r.selected, b)
	}
	const excluded = "Do not replace originals"
	add("excluded", "out_of_scope", "a", excluded)
	add("scope", "scope", "a", "Studio only")
	add("description", "description", "a", "Studio only")
	add("ac/1", "acceptance", "a", "Verify locally")
	add("ancestor/root/excluded", "out_of_scope", "root", excluded)
	add("ancestor/root/ac/1", "acceptance", "root", "Inspect exception")
	u := WorkReuse{Scope: "session"}
	first := readSections(t, u, r)
	s := first.Tickets[0].Text
	if strings.Count(s, excluded) != 1 || !strings.Contains(s, "同本票 (v1)") || !strings.Contains(s, "Inspect exception") || strings.Count(s, "Studio only") != 1 {
		t.Fatal(s)
	}
	u.Present = first.RulesID
	again := readSections(t, u, r)
	s = again.Tickets[0].Text
	if !again.RulesPresent || strings.Contains(s, "Inspect exception") || strings.Contains(s, "Studio only") ||
		!strings.Contains(s, excluded) || !strings.Contains(s, "Verify locally") || !slices.Equal(first.Ancestors, again.Ancestors) {
		t.Fatal(again)
	}
	for _, field := range []string{"ancestor/root/ac/1", "ancestor/root/excluded", "ac/1", "description", "scope"} {
		changed := r
		changed.selected = slices.Clone(r.selected)
		for i, b := range changed.selected {
			if b.ID == field {
				changed.selected[i].Text += " except after 5pm"
			}
		}
		got := readSections(t, u, changed)
		if got.RulesPresent || !strings.Contains(got.Tickets[0].Text, "except after 5pm") || !strings.Contains(got.Tickets[0].Text, "Inspect exception") {
			t.Fatal(field, got)
		}
	}
	if !readSections(t, u, r).RulesPresent {
		t.Fatal("mutated original")
	}
}

func TestWorkMemoryProvenance(t *testing.T) {
	const meta = "---\nschema_version: '1.0'\nvisibility: private\nupdated_at: '2026-01-02T03:04:05Z'\nsource:\n  imported_sha256: "
	const tail = "\n  exception: 仅限本人\n---\n# Notes\nupdated_at: '2026-01-02T03:04:05Z'\nDo not overwrite."
	r := workFixture(t, "a", "1")
	hash := strings.Repeat("a", 64)
	b := sample("charter/memory", meta+hash+tail, true)
	b.Kind, b.Authority, b.Refs[0].Source = "charter", "verified", "memory"
	r.selected = append(r.selected, b)
	u := WorkReuse{Scope: "session"}
	first := readSections(t, u, r)
	s := first.Tickets[0].Text
	if strings.Contains(s, hash) || !strings.Contains(s, "仅限本人") || !strings.Contains(s, "private") || !strings.Contains(s, "Do not overwrite") || strings.Count(s, "2026-01-02") != 1 {
		t.Fatal(s)
	}
	if !strings.Contains(readSections(t, WorkReuse{Full: true}, r).Tickets[0].Text, hash) {
		t.Fatal("missing full source")
	}
	u.Present = first.RulesID
	r.selected[len(r.selected)-1].Text = meta + strings.Repeat("f", 64) + tail
	if readSections(t, u, r).RulesPresent {
		t.Fatal("ignored original metadata change")
	}
	for _, raw := range []string{meta + hash, meta + hash + "\n---\n", meta + hash + "\n---\n\n", meta + "|\n" + hash + tail} {
		if compactProvenance(raw) != raw {
			t.Fatal("unsafe header projection")
		}
	}
}

func TestPresentRulesAreScopedAndAlwaysRechecked(t *testing.T) {
	r := workFixture(t, "a", "1")
	render := func(r Result, u WorkReuse) WorkView {
		v, err := RenderWork([]string{"DEMO-a"}, []Result{r}, 4096, u)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	u := WorkReuse{Scope: "session"}
	first := render(r, u)
	if !strings.Contains(first.Tickets[0].Text, "Shared restrictions") || first.RulesPresent || len(first.RulesID) != 32 {
		t.Fatal(first)
	}
	u.Present = first.RulesID
	again := render(r, u)
	if !again.RulesPresent || strings.Contains(again.Tickets[0].Text, "Shared restrictions") || !strings.Contains(again.Tickets[0].Text, "不得覆盖") || !strings.Contains(again.Tickets[0].Text, "local requirement") {
		t.Fatal(again)
	}
	for _, change := range []func(*Result, *WorkReuse){
		func(_ *Result, u *WorkReuse) { u.Scope = "other" },
		func(r *Result, _ *WorkReuse) { r.Basis.MemorySnapshot = "new" },
		func(r *Result, _ *WorkReuse) { r.Basis.ProjectID = "different" },
		func(r *Result, _ *WorkReuse) { r.Basis.CompilerVersion = "next" },
		func(r *Result, _ *WorkReuse) { *r = workFixture(t, "a", "2") },
		func(_ *Result, u *WorkReuse) { u.Present = "" },
	} {
		updated, scope := r, u
		change(&updated, &scope)
		got := render(updated, scope)
		if got.RulesPresent || !strings.Contains(got.Tickets[0].Text, "Shared restrictions") {
			t.Fatal(got)
		}
	}
	for i := range r.selected {
		if r.selected[i].Kind == "instruction" {
			r.selected[i].Text += " 最后一条不得交付"
		}
	}
	if got := render(r, u); got.RulesPresent || !strings.Contains(got.Tickets[0].Text, "不得交付") {
		t.Fatal(got)
	}
	r.Status = "partial"
	if _, err := RenderWork([]string{"DEMO-a"}, []Result{r}, 4096, u); err == nil {
		t.Fatal("partial result reused")
	}
}

func TestCoalesceExactDuplicateFieldsOnly(t *testing.T) {
	field := func(id string) Block {
		return Block{ID: id, Kind: id, Text: "same", Authority: "requirement", Refs: []SourceRef{{Source: "hub", ObjectID: "t", Version: "1", Locator: id}}}
	}
	a, b := field("scope"), field("description")
	if got := displayBlocks([]Block{a, b}); len(got) != 1 || got[0].ID != "scope+description" {
		t.Fatal(got)
	}
	for _, modify := range []func(*Block){
		func(c *Block) { c.Text += " 不得提交" },
		func(c *Block) { c.Refs[0].Version = "2" },
		func(c *Block) { c.Refs[0].ObjectID = "different" },
		func(c *Block) { c.Group = "atomic" },
		func(c *Block) { c.Kind = "acceptance" },
	} {
		b := field("description")
		modify(&b)
		if got := displayBlocks([]Block{a, b}); len(got) != 2 {
			t.Fatal(got)
		}
	}
}
