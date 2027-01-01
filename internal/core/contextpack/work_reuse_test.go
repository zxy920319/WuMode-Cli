package contextpack

import (
	"strings"
	"testing"
)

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
