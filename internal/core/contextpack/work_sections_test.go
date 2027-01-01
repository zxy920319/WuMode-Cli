package contextpack

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func sectionResult(t *testing.T, id, title, body string) Result {
	t.Helper()
	r := workFixture(t, id, "1")
	for i, b := range r.selected {
		if b.Kind == "instruction" {
			r.selected[i].Text = body
		}
	}
	r.selected = append(r.selected, Block{ID: "goal", Kind: "goal", Text: title, Authority: "requirement"})
	return r
}

func readSections(t *testing.T, u WorkReuse, rs ...Result) WorkView {
	t.Helper()
	var keys []string
	for _, r := range rs {
		keys = append(keys, "DEMO-"+r.Basis.TicketID)
	}
	v, e := RenderWork(keys, rs, 64000, u)
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func TestAutomaticSections(t *testing.T) {
	const intro = "# 手册\n通用说明\n"
	const target = "## 珊瑚移栽\n清点苗床。\n### 水温\n填写读数。\n"
	const other = "## 木材烘干\n记录密度。\n"
	const safety = "## 晚到的补充\n更正：全局禁止在审批前写入。\n"
	for _, doc := range []string{intro + target + other + safety, intro + other + strings.Replace(target, "。", "！", 1) + safety, intro + safety + target + other} {
		got := readSections(t, WorkReuse{}, sectionResult(t, "1", "整理珊瑚移栽日志", doc))
		s := got.Tickets[0].Text
		if got.Expand == "" || strings.Contains(s, "木材") || !strings.Contains(s, "水温") || !strings.Contains(s, "全局禁止") || !strings.Contains(s, "local requirement") {
			t.Fatal(s)
		}
	}
}

func TestSectionProtection(t *testing.T) {
	const doc = "# Manual\nAlways keep this.\n## Kilns\nRead [timber](#timber).\n## Timber\nSee [resin](#resin).\n## Resin\nTape samples.\n## Globally\nMust not proceed.\n## Other\nExtra unrelated details.\n"
	u := WorkReuse{Scope: "one"}
	r := sectionResult(t, "1", "Kilns", doc)
	first := readSections(t, u, r)
	s := first.Tickets[0].Text
	if !strings.Contains(s, "Tape samples") || strings.Contains(s, "Extra unrelated") || !strings.Contains(s, "Must not") {
		t.Fatal(first)
	}
	for name, doc := range map[string]string{
		"cross-file":   doc + "See [more](other.md#Appendix).",
		"unstructured": "plain text\nKilns\nExtra unrelated details.",
		"unresolved":   strings.Replace(doc, "#timber", "#missing", 1),
		"ambiguity":    doc + "## Timber\nmore",
		"unclosed":     doc + "~~~go\n",
		"hierarchy":    doc + "#### Skipped\n",
		"unknown":      strings.ReplaceAll(doc, "Kilns", "Clocks"),
	} {
		got := readSections(t, u, sectionResult(t, "1", "Kilns", doc))
		if got.Expand != "" || !strings.Contains(got.Tickets[0].Text, "Extra unrelated") {
			t.Fatal(name, got)
		}
	}
	fenced := strings.Replace(doc, "## Kilns\n", "## Kilns\n~~~md\n## not a heading\nfenced data\n~~~\n", 1)
	if !strings.Contains(readSections(t, u, sectionResult(t, "a", "Kilns", fenced)).Tickets[0].Text, "fenced data") {
		t.Fatal("split code fence")
	}
	saved := WorkReuse{Scope: "one", Present: first.RulesID}
	for name, edit := range map[string]string{"relevant": strings.Replace(doc, "Tape", "Collect", 1), "irrelevant": doc + "A second detail.", "correction": doc + "\nException: stop here."} {
		got := readSections(t, saved, sectionResult(t, "a", "Kilns", edit))
		if got.RulesPresent || name == "relevant" && !strings.Contains(got.Tickets[0].Text, "Collect samples") || name == "correction" && !strings.Contains(got.Tickets[0].Text, "stop here") {
			t.Fatal(name, got)
		}
	}
	r.selected = append(r.selected, Block{ID: "ancestor/p/ac/2", Kind: "acceptance", Text: "Also examine Other", Authority: "requirement"})
	if !strings.Contains(readSections(t, saved, r).Tickets[0].Text, "Extra unrelated") {
		t.Fatal("ancestor requirement missed")
	}
}

func TestMixedSectionsAndReplay(t *testing.T) {
	const body = "# Handbook\ncommon intro\n## Optics\nAlign the lens.\n## Tides\nMeasure sea level.\n## Other\nambient details\n## Global constraints\nAllow no exceptions.\n"
	a, b := sectionResult(t, "a", "Optics", body), sectionResult(t, "b", "Tides", body)
	u := WorkReuse{Scope: "scope"}
	got := readSections(t, u, a, b)
	wire, _ := json.Marshal(got)
	for _, s := range []string{"common intro", "Align the lens", "Measure sea level", "Allow no exceptions"} {
		if strings.Count(string(wire), s) != 1 {
			t.Fatalf("expected one %s: %s", s, wire)
		}
	}
	if strings.Contains(string(wire), "ambient details") {
		t.Fatal(got)
	}
	for i, item := range got.Tickets {
		s := item.Text
		for _, j := range item.Uses {
			s += " " + got.Shared[j-1]
		}
		if !strings.Contains(s, "Allow no exceptions") || strings.Contains(s, "Align the lens") != (i == 0) || strings.Contains(s, "Measure sea level") != (i == 1) {
			t.Fatal(i, s)
		}
	}
	saved := WorkReuse{Scope: "scope", Present: got.RulesID}
	warm := readSections(t, saved, a, b)
	if !warm.RulesPresent || warm.Expand != "" || !strings.Contains(warm.Tickets[0].Text, "local requirement") {
		t.Fatal(warm)
	}
	if readSections(t, saved, b, a).RulesPresent {
		t.Fatal("reused a different projection")
	}
	single := readSections(t, u, a)
	saved.Present = single.RulesID
	a.labels = []string{"Tides", "internal-label-never-emit"}
	withLabel := readSections(t, saved, a)
	raw, _ := json.Marshal(withLabel)
	if withLabel.RulesPresent || !strings.Contains(string(raw), "Measure sea level") || strings.Contains(string(raw), "internal-label-never-emit") {
		t.Fatal(withLabel)
	}
	if v := readSections(t, WorkReuse{Full: true, Present: single.RulesID}, a); v.RulesPresent || v.Expand != "" || !strings.Contains(v.Tickets[0].Text, "ambient details") {
		t.Fatal(v)
	}
	for i, block := range b.selected {
		if block.Kind == "instruction" {
			b.selected[i].Text += "changed"
		}
	}
	if _, err := RenderWork([]string{"A", "B"}, []Result{a, b}, 32000, u); err == nil || err.Error() != "source_conflict" {
		t.Fatal("conflict hidden by projection")
	}
	for _, block := range a.selected {
		if block.Kind == "instruction" && block.Text != body {
			t.Fatal("mutated source")
		}
	}
}

func TestDocumentScopeDoesNotDependOnDomain(t *testing.T) {
	for _, name := range []string{"Lichen", "陶瓷", "Obsidian", "褐藻", "Zynorax", "Arpèges"} {
		r := sectionResult(t, "leaf", name, "# Handbook\n## "+name+"\nTARGET\n## Appendix\nEXTRA\n## Diagnostic\nNO exceptions.\n")
		v := readSections(t, WorkReuse{}, r)
		text := v.Tickets[0].Text
		if !strings.Contains(text, "TARGET") || !strings.Contains(text, "NO exceptions") || strings.Contains(text, "EXTRA") {
			t.Fatal(text)
		}
		r.unclearLabels = true
		if got := readSections(t, WorkReuse{}, r); got.Expand != "" || !strings.Contains(got.Tickets[0].Text, "EXTRA") {
			t.Fatal("did not preserve unclear input")
		}
	}
}

func TestSectionGrowth(t *testing.T) {
	// Use the ordinary work compiler from authorized blocks to final JSON.
	var base string
	for _, n := range []int{1, 10} {
		in := fixture()
		in.Basis.FactsRevision = "checked"
		goal := sample("goal", "Inspect mosaics", true)
		goal.Kind, goal.Authority = "goal", "requirement"
		body := "# Workshop\n## Mosaics\nPreserve the grout.\n## Common rules\nAlways isolate samples.\n"
		for i := 0; i < n; i++ {
			body += fmt.Sprintf("## Almanac %d\n%s\n", i, strings.Repeat("Stellar ephemeris data. ", 90))
		}
		policy := sample("spec/demo", body, true)
		policy.Kind, policy.Authority = "spec", "policy"
		in.Blocks = append(in.Blocks, goal, policy)
		r, err := Compile(in, Options{Purpose: "work", Mode: "full", Budget: 64000})
		if err != nil {
			t.Fatal(err)
		}
		focused := readSections(t, WorkReuse{}, r)
		full := readSections(t, WorkReuse{Full: true}, r)
		s := focused.Tickets[0].Text
		if !strings.Contains(s, "grout") || !strings.Contains(s, "isolate") || strings.Contains(s, "ephemeris") || base != "" && s != base {
			t.Fatal("noise changed decisions")
		}
		base = s
		f, _ := json.Marshal(full)
		a, _ := json.Marshal(focused)
		t.Logf("chapters=%d full=%d focused=%d UTF-8 bytes", n, len(f), len(a))
	}
}
