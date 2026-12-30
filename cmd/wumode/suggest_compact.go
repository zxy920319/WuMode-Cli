package main

import (
	"bytes"
	"encoding/json"
	"io"
	"sort"
)

// Apply the display limit after choosing from the whole checked sample.
// Never promote a blocked or already running ticket to a suggested start.
func (s suggestion) compact() suggestion {
	rank := func(row suggestionRow) int {
		if row.Key == s.Choice {
			return 0
		}
		switch row.Reason {
		case "investigate", "source_changed":
			return 1
		case "ready_for_review":
			return 2
		case "already_in_progress", "existing_assignment_or_run":
			return 3
		default:
			return 4
		}
	}
	rows := append([]suggestionRow{}, s.Candidates...)
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rank(rows[i]), rank(rows[j])
		if a == 2 && b == 2 {
			return rows[i].Dependents > rows[j].Dependents
		}
		return a < b
	})
	if len(rows) > 3 {
		rows = rows[:3]
		s.Partial = true
	}
	s.Candidates = rows
	// Keep conflict details, exceptions and any unfamiliar limitations.
	limits := []string{"Recheck owner, permission and blockers."}
	for _, warning := range s.Limits {
		switch warning {
		case "Visible history only. Compare ready candidates by dependent count, then board order. Other blockers may remain.",
			"Owner, capacity and permission to act are unconfirmed. Recheck the current identity, context, ownership and dependencies before any action.",
			"Review full requirements and evidence before acting.",
			"Project overview does not establish ticket ownership, blockers or acceptance.":
			continue
		case "Sample truncated at eight rows or four ticket reads.":
			warning = "Partial sample (8 rows/4 reads)."
		case "Review the referenced publications. Plain text and proposals are not applied here.":
			warning = "Check sources; proposals excluded."
		case "No recent delivery records returned. Progress unknown.":
			warning = "Progress unknown."
		}
		limits = append(limits, warning)
	}
	if s.Partial {
		limits = append(limits, "More: --format json next --suggest")
	}
	s.Limits = limits
	return s
}

func writeCompactSuggestion(raw []byte, out io.Writer) error {
	var s suggestion
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&s) != nil || s.Candidates == nil || s.Action == "" {
		return invalid
	}
	if g, ok := s.Basis["guidance"].(map[string]any); ok {
		compactGuidance(g, s.Project.String())
	}
	return json.NewEncoder(out).Encode(s.compact())
}
