package contextpack

import (
	"strings"
	"testing"
)

func TestWorkSharedProse(t *testing.T) {
	const repeated = "Review the original invoice and its item quantities before settlement. Never round up."
	makeResult := func(id, extra string) Result {
		r := workFixture(t, id, "3")
		for _, data := range [][2]string{{"one", "First\n\n" + repeated}, {"two", "Second\n\n" + repeated + extra + "\n\nException for returns."}} {
			b := sample("spec/"+data[0], data[1], true)
			b.Kind, b.Authority, b.Refs[0].ObjectID = "spec", "policy", data[0]
			r.selected = append(r.selected, b)
		}
		return r
	}
	u := WorkReuse{Scope: "session"}
	r := makeResult("a", "")
	first := readSections(t, u, r)
	s := first.Tickets[0].Text
	if strings.Count(s, repeated) != 1 || strings.Count(s, "【同文1】") != 2 || !strings.Contains(s, "Exception for returns.") || !strings.Contains(s, "spec/one") || !strings.Contains(s, "spec/two") {
		t.Fatal(s)
	}
	if full := readSections(t, WorkReuse{Full: true}, r); strings.Count(full.Tickets[0].Text, repeated) != 2 {
		t.Fatal(full)
	}
	u.Present = first.RulesID
	if !readSections(t, u, r).RulesPresent {
		t.Fatal("lost replay")
	}
	for _, change := range []string{" unless approved.", "【同文1】", "\n~~~", "\nAnother condition."} {
		v := readSections(t, u, makeResult("a", change))
		if v.RulesPresent || strings.Count(v.Tickets[0].Text, repeated) != 2 {
			t.Fatal(change, v)
		}
	}
	// A ticket without the first document must not rely on its text.
	other := makeResult("b", "")
	other.selected = append(other.selected[:len(other.selected)-2], other.selected[len(other.selected)-1])
	mixed := readSections(t, u, r, other)
	for _, item := range mixed.Tickets {
		text := item.Text
		for _, i := range item.Uses {
			text += "\n" + mixed.Shared[i-1]
		}
		if !strings.Contains(text, repeated) || strings.Contains(text, "【同文") {
			t.Fatal(text)
		}
	}
	both := readSections(t, u, r, makeResult("b", ""))
	if strings.Count(strings.Join(both.Shared, "\n"), repeated) != 1 {
		t.Fatal(both)
	}
}
