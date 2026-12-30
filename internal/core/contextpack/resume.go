package contextpack

import (
	"strings"
	"unicode/utf8"
)

// ResumePreview is a display-only index into this exact compiler selection.
// IDs locate the original blocks in the expanded JSON. Never infer completion
// from prose, from the absence of an observation, or from a prior snapshot.
func (r Result) ResumePreview(key string) any {
	if r.Purpose != "resume" || r.Mode != "preview" {
		return r
	}
	type line struct {
		ID        string `json:"id"`
		Authority string `json:"authority"`
		Text      string `json:"text"`
	}
	type view struct {
		Ticket       string   `json:"ticket_key"`
		Status       string   `json:"status"`
		Basis        Basis    `json:"basis"`
		Missing      []Gap    `json:"missing,omitempty"`
		Conflicts    []Gap    `json:"conflicts,omitempty"`
		Restrictions []string `json:"restrictions"`
		Advice       string   `json:"advice,omitempty"`
		Items        []line   `json:"items"`
		Omitted      []string `json:"omitted,omitempty"`
		Shortened    []string `json:"shortened,omitempty"`
		Next         string   `json:"next"`
	}
	v := view{Ticket: key, Status: r.Status, Basis: r.Basis, Missing: r.Missing, Conflicts: r.Conflicts, Restrictions: r.Restrictions, Advice: r.Advice, Omitted: append([]string(nil), r.Omitted...), Next: "Read only. Verify acceptance, owner and versions in context. Expand IDs: --format json"}
	for _, b := range r.selected {
		// Preserve the compiler's order (including blocker recovery steps).
		if b.State == "historical" || b.Kind == "description" || b.Kind == "status" || b.Kind == "knowledge" {
			v.Omitted = append(v.Omitted, b.ID)
			continue
		}
		text := b.Text
		limit := 0
		switch {
		case b.Kind == "instruction" || b.Kind == "spec":
			limit = 90
		case strings.HasPrefix(b.ID, "ancestor/") && b.Kind == "goal":
			limit = 90
		case b.Kind == "progress" || b.Kind == "goal" || b.Kind == "ticket":
			limit = 160
		}
		if limit > 0 && utf8.RuneCountInString(text) > limit {
			text = string([]rune(text)[:limit]) + "…"
			v.Shortened = append(v.Shortened, b.ID)
		}
		v.Items = append(v.Items, line{b.ID, b.Authority, literal(text)})
	}
	return v
}
