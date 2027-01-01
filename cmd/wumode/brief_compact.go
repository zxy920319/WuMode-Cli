package main

import (
	"bytes"
	"encoding/json"
	"io"
)

// A missing source_project denotes the enclosing project. Keep source
// positions stable because rules and conflicts reference them by index.
func compactGuidance(g map[string]any, project string) []any {
	if a, ok := g["rules"].([]any); ok && len(a) == 0 {
		delete(g, "rules")
	}
	refs, _ := g["sources"].([]any)
	for _, ref := range refs {
		s, _ := ref.(map[string]any)
		if project != "" && s["source_project"] == project {
			delete(s, "source_project")
		}
	}
	return refs
}

// Project the already checked read. Keep version numbers exact and preserve
// new warnings by default. This view cannot be used as a write request.
func compactBrief(raw []byte, out io.Writer) error {
	var doc map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&doc) != nil {
		return invalid
	}
	v, ok := doc["verified"].(map[string]any)
	if !ok {
		return invalid
	}
	// A ticket key is unambiguous in its project. Execution ownership and
	// busy/changed flags remain visible, even when there is no progress.
	if key, ok := v["ticket_key"].(string); ok && key != "" {
		delete(v, "ticket_id")
		delete(v, "snapshot_id")
	}
	for _, k := range []string{"dependencies", "requirements", "principles"} {
		if a, ok := v[k].([]any); v[k] == nil || ok && len(a) == 0 {
			delete(v, k)
		}
	}
	if v["execution_id"] == nil {
		delete(v, "execution_id")
	}
	if g, ok := v["guidance"].(map[string]any); ok {
		project, _ := v["project_id"].(string)
		refs := compactGuidance(g, project)
		// Drop only the exact instruction duplicated by a guidance reference.
		if reqs, ok := v["requirements"].([]any); ok {
			keep := reqs[:0]
			for _, r := range reqs {
				item, _ := r.(map[string]any)
				duplicate := false
				for _, ref := range refs {
					s, _ := ref.(map[string]any)
					if item["kind"] == "instruction" && s["kind"] == "instruction" && item["id"] == s["document_id"] && item["version"] == s["revision"] {
						duplicate = true
						break
					}
				}
				if !duplicate {
					keep = append(keep, r)
				}
			}
			if len(keep) > 0 {
				v["requirements"] = keep
			} else {
				delete(v, "requirements")
			}
		}
	}
	gaps, _ := doc["unconfirmed"].([]any)
	for i, g := range gaps {
		switch g {
		case "Review full requirements and evidence before acting.":
			gaps[i] = "Verify requirements and evidence before action."
		case "Owner unknown. No assignment to caller confirmed.":
			gaps[i] = "Owner unconfirmed."
		case "Review the referenced publications. Plain text and proposals are not applied here.":
			gaps[i] = "Review sources; plain text and proposals excluded."
		case "Project overview does not establish ticket ownership, blockers or acceptance.":
			gaps[i] = "Owner, blockers and acceptance unknown."
		case "Clarify how this ticket contributes to the project outcome. Keep both goals.":
			gaps[i] = "Check alignment; keep both goals."
		}
	}
	// Never replace a decision or a scheduling restriction with generic advice.
	if v["clarification"] != nil || v["state"] == "backlog" || v["intent"] == "implement" {
		return json.NewEncoder(out).Encode(doc)
	}
	doc["next"] = "Resolve missing requirements before action. Expand: --format json"
	if doc["source"] == "board.overview" {
		doc["next"] = "Choose a ticket before action. Expand: --format json"
	}
	if intent, ok := v["intent"].(string); ok && (intent == "idea" || intent == "review" || intent == "retro") {
		doc["next"] = briefFocus[intent] + " Expand: --format json"
	}
	return json.NewEncoder(out).Encode(doc)
}
