package main

import (
	"encoding/json"
	"io"
	"slices"
)

// Page only the local view. A digest lets a reader detect changes between
// requests, including reordering. Keep unknown fields on the full response.
func agendaPage(raw []byte, page int, out io.Writer) error {
	const size = 15
	var envelope, ctx map[string]json.RawMessage
	var rows []map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil || json.Unmarshal(envelope["context"], &ctx) != nil || json.Unmarshal(ctx["rows"], &rows) != nil || page < 1 || page > max(1, (len(rows)+size-1)/size) {
		return invalid
	}
	start := (page - 1) * size
	end := min(len(rows), start+size)
	visible := rows[start:end]
	fields := []string{"TicketKey", "Title", "Kind", "Start", "End", "Zone", "AllDay", "Project", "Status", "Delivery", "Version", "SlotVersion"}
	shared := map[string]json.RawMessage{}
	if len(visible) > 0 {
		fields = slices.DeleteFunc(fields, func(key string) bool {
			value := visible[0][key]
			if key == "Title" || key == "TicketKey" && value != nil {
				return false
			}
			for _, r := range visible[1:] {
				if string(r[key]) != string(value) {
					return false
				}
			}
			if value != nil {
				shared[key] = value
			}
			return true
		})
	}
	values := make([][]json.RawMessage, len(visible))
	for i, r := range visible {
		values[i] = make([]json.RawMessage, len(fields))
		for j, key := range fields {
			values[i][j] = r[key]
		}
	}
	view := map[string]any{"columns": fields, "rows": values, "common": shared, "page": page, "total": len(rows), "basis": bindingDigest(ctx["rows"])[:20], "expand": "Use --format json without --page for IDs, occurrence, rule and delivery details before edits."}
	if end < len(rows) {
		view["next_page"] = page + 1
	}
	ctx["rows"], _ = json.Marshal(view)
	envelope["context"], _ = json.Marshal(ctx)
	return json.NewEncoder(out).Encode(envelope)
}
