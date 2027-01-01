package contextpack

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Work uses current requirements and operative evidence. Keep atomic groups,
// including corrections to retained facts. Never guess which lines of a
// free-form publication are optional.
func workBlocks(blocks []Block) []Block {
	groups := map[string]bool{}
	keep := func(b Block) bool {
		if b.Required {
			return true
		}
		if b.State == "historical" || b.State == "archived" {
			return false
		}
		switch b.Kind {
		case "idea", "progress", "receipt", "merge", "delivery", "acceptance", "checks", "runtime", "deployment", "knowledge":
			return true
		}
		return b.Authority == "policy" || b.Authority == "requirement"
	}
	for _, b := range blocks {
		if b.Group != "" && keep(b) {
			groups[b.Group] = true
		}
	}
	out := make([]Block, 0, len(blocks))
	for _, b := range blocks {
		if keep(b) || groups[b.Group] {
			b.Required = true
			out = append(out, b)
		}
	}
	return out
}

type WorkView struct {
	// Tickets refer to the numbered common sources by index, starting at 1.
	Shared  []string     `json:"shared,omitempty"`
	Tickets []WorkTicket `json:"tickets"`
}
type WorkTicket struct {
	Key  string `json:"key"`
	Uses []int  `json:"uses,omitempty"`
	Text string `json:"text"`
}

// RenderWork accepts only fully verified results of one authorized read.
// The private envelope stays with the caller for change detection. This
// display is not a baseline receipt and cannot authorize a lifecycle write.
func RenderWork(keys []string, results []Result, budget int) (WorkView, error) {
	var view WorkView
	if len(keys) == 0 || len(keys) != len(results) {
		return view, Fail("invalid_input")
	}
	type commonKey struct {
		id, kind, authority, group, state string
		ref                               SourceRef
	}
	eligible := func(b Block) bool {
		return len(b.Refs) == 1 && (b.Kind == "instruction" || b.Kind == "spec" || b.Kind == "charter" || strings.HasPrefix(b.ID, "ancestor/"))
	}
	keyFor := func(b Block) commonKey { return commonKey{b.ID, b.Kind, b.Authority, b.Group, b.State, b.Refs[0]} }
	type entry struct {
		text         string
		count, index int
	}
	shared := map[commonKey]*entry{}
	seen := map[string]bool{}
	var commit string
	for _, r := range results {
		if r.Status != "complete" || r.Purpose != "work" || r.Mode != "full" || len(r.selected) == 0 || r.Basis.ProjectID != results[0].Basis.ProjectID || seen[r.Basis.TicketID] {
			return WorkView{}, Fail("required_unavailable")
		}
		seen[r.Basis.TicketID] = true
		if r.Basis.MemoryCommit != "" {
			if commit != "" && commit != r.Basis.MemoryCommit {
				return WorkView{}, Fail("source_changed")
			}
			commit = r.Basis.MemoryCommit
		}
		for _, b := range r.selected {
			if !eligible(b) {
				continue
			}
			k := keyFor(b)
			if e := shared[k]; e != nil {
				if e.text != b.Text {
					return WorkView{}, Fail("source_conflict")
				}
				e.count++
			} else {
				shared[k] = &entry{text: b.Text, count: 1}
			}
		}
	}
	for i, r := range results {
		ticket := WorkTicket{Key: keys[i]}
		var local []string
		for _, b := range r.selected {
			line := renderLine(b)
			if eligible(b) {
				k := keyFor(b)
				line += " (v" + literal(k.ref.Version) + ")"
				e := shared[k]
				if e.count > 1 {
					if e.index == 0 {
						view.Shared = append(view.Shared, line)
						e.index = len(view.Shared)
					}
					ticket.Uses = append(ticket.Uses, e.index)
					continue
				}
			}
			local = append(local, line)
		}
		ticket.Text = strings.Join(local, "\n")
		view.Tickets = append(view.Tickets, ticket)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		return WorkView{}, Fail("invalid_input")
	}
	if units := utf8.RuneCount(raw) + 1; units > budget {
		p := Fail("budget_required")
		p.RequiredUnits = units
		return WorkView{}, p
	}
	return view, nil
}
