package contextpack

import (
	"encoding/json"
	"fmt"
	"slices"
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
	RulesPresent bool   `json:"rules_present,omitempty"`
	RulesID      string `json:"rules_id,omitempty"`
	Expand       string `json:"expand,omitempty"`
	// Tickets refer to the numbered common sources by index, starting at 1.
	Ancestors []string     `json:"ancestors,omitempty"`
	Shared    []string     `json:"shared,omitempty"`
	Tickets   []WorkTicket `json:"tickets"`
}
type WorkTicket struct {
	Key  string `json:"key"`
	Uses []int  `json:"uses,omitempty"`
	Text string `json:"text"`
}

// RenderWork accepts only fully verified results of one authorized read.
// The private envelope stays with the caller for change detection. This
// display is not a baseline receipt and cannot authorize a lifecycle write.
func RenderWork(keys []string, results []Result, budget int, reuse WorkReuse) (WorkView, error) {
	var view WorkView
	if len(keys) == 0 || len(keys) != len(results) {
		return view, Fail("invalid_input")
	}
	type commonKey struct {
		id, kind, authority, group, state string
		ref                               SourceRef
		text                              string
	}
	eligible := func(b Block) bool {
		return len(b.Refs) == 1 && (b.Kind == "instruction" || b.Kind == "spec" || b.Kind == "charter" || strings.HasPrefix(b.ID, "ancestor/"))
	}
	keyFor := func(b Block) commonKey {
		return commonKey{b.ID, b.Kind, b.Authority, b.Group, b.State, b.Refs[0], b.Text}
	}
	type entry struct {
		count, index int
	}
	shared := map[commonKey]*entry{}
	seen := map[string]bool{}
	var commit string
	// Compare original source blocks before any display-only coalescing.
	sources := map[commonKey]string{}
	displays := make([][]Block, len(results))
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
			k.text = "" // compare the entire source, before any projection
			if text, found := sources[k]; found && text != b.Text {
				return WorkView{}, Fail("source_conflict")
			}
			sources[k] = b.Text
		}
	}
	for i, r := range results {
		view.Tickets = append(view.Tickets, WorkTicket{Key: keys[i]})
		displays[i] = displayBlocks(r.selected)
		if !reuse.Full {
			for j, b := range displays[i] {
				if b.ID == "charter/memory" && reusableRule(b) {
					displays[i][j].Text = compactProvenance(b.Text)
				}
			}
		}
	}
	if !reuse.Full && focusSections(results, displays) {
		view.Expand = "按票选节。范围变化或不明确时用 work --full 加原票号复核。"
	}
	if !reuse.Full {
		shareProse(displays)
	}
	view.RulesID = reuse.rulesID(results, displays)
	view.RulesPresent = view.RulesID != "" && view.RulesID == reuse.Present
	if view.RulesPresent {
		view.Expand = ""
	}
	ancestorLabels := map[string]string{}
	for i := range displays {
		// Assign stable source indices before replay drops held fields.
		for _, b := range displays[i] {
			if rest, ok := strings.CutPrefix(b.ID, "ancestor/"); ok {
				if id, _, ok := strings.Cut(rest, "/"); ok && id != "" && ancestorLabels[id] == "" {
					view.Ancestors = append(view.Ancestors, id)
					ancestorLabels[id] = fmt.Sprint(len(view.Ancestors))
				}
			}
		}
		if view.RulesPresent {
			displays[i] = slices.DeleteFunc(displays[i], func(b Block) bool {
				return reusableRule(b) || heldDefinition(b)
			})
		}
		for _, b := range displays[i] {
			if !eligible(b) {
				continue
			}
			k := keyFor(b)
			if shared[k] == nil {
				shared[k] = &entry{}
			}
			shared[k].count++
		}
	}
	for i := range results {
		ticket := &view.Tickets[i]
		var local []string
		for _, b := range displays[i] {
			label := b
			if strings.HasPrefix(b.ID, "ancestor/") {
				id, field, ok := strings.Cut(strings.TrimPrefix(b.ID, "ancestor/"), "/")
				if ok && id != "" {
					label.ID = "ancestor/" + ancestorLabels[id] + "/" + field
				}
			}
			line := renderLine(label)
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
