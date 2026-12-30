package contextpack

import (
	"strings"
	"unicode/utf8"
)

// Compact is a display projection, never a new baseline. Only finish's selected
// blocks are used. Avoid parsing rendered Markdown or displaying private inputs.
func (r Result) Compact() any {
	if r.Mode == "full" || len(r.selected) == 0 {
		return r
	}
	view := map[string]any{"schema": "wumode.compact.v1", "mode": r.Mode, "purpose": r.Purpose, "basis": r.Basis, "status": r.Status, "missing": r.Missing, "conflicts": r.Conflicts, "omitted": r.Omitted, "restrictions": r.Restrictions, "advice": r.Advice}
	if r.Advice == "" {
		delete(view, "advice")
	}
	if r.Mode == "pointer" {
		view["pointer"] = literal(r.selected[0].Text)
		return view
	}
	type source [3]string
	sources := []source{}
	indexes := map[source]int{}
	rows := [][]any{}
	shortened := []int{}
	for _, b := range r.selected {
		refs := [][]any{}
		for _, ref := range b.Refs {
			obj := source{ref.Source, ref.ObjectID, ref.Version}
			i, found := indexes[obj]
			if !found {
				i = len(sources)
				indexes[obj] = i
				sources = append(sources, obj)
			}
			loc := ref.Locator
			if strings.Contains(loc, "{id}") {
				refs = append(refs, []any{i, loc, "literal"})
				continue
			}
			if len(ref.ObjectID) == 36 {
				loc = strings.ReplaceAll(loc, ref.ObjectID, "{id}")
			}
			refs = append(refs, []any{i, loc})
		}
		text := b.Text
		limit := 120
		if strings.HasPrefix(b.ID, "ancestor/") || b.Kind == "instruction" || b.Kind == "spec" || b.Kind == "knowledge" {
			limit = 20
		}
		if b.Kind == "advice" || b.Authority == "verified" || r.Mode == "delta" {
			limit = 0
		}
		if limit > 0 && utf8.RuneCountInString(text) > limit {
			text = string([]rune(text)[:limit]) + "…"
			shortened = append(shortened, len(rows))
		}
		row := []any{b.Authority, b.State, refs, literal(text)}
		if len(b.Refs) == 0 || b.ID != b.Refs[0].Locator {
			row = append(row, b.ID)
		}
		rows = append(rows, row)
	}
	view["layout"] = "rows: authority,state,refs,text[,id]. refs: [source index,locator]. sources: origin,id,version. Replace {id} unless literal. Zero-based."
	view["sources"], view["rows"], view["shortened"] = sources, rows, shortened
	view["expand"] = "Repeat same input with --format json. Compare basis before relying on text."
	return view
}
