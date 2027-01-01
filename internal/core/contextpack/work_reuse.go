package contextpack

import (
	"encoding/json"
	"strings"
)

// Present is an assertion by the caller that this complete set of rules
// remains in context. A digest is never proof of authority or a stored baseline.
type WorkReuse struct {
	Scope   string // bound by the caller to the current grant and session
	Present string
}

func reusableRule(b Block) bool {
	if b.Group != "" || len(b.Refs) != 1 || b.State != "" {
		return false
	}
	switch b.Kind {
	case "charter":
		if b.ID == "charter/memory" {
			return b.Authority == "verified" && b.Refs[0].Source == "memory"
		}
	case "spec", "instruction":
	default:
		return false
	}
	return b.Authority == "policy" && b.Refs[0].Source == "hub"
}

func (u WorkReuse) rulesID(r Result) string {
	if u.Scope == "" {
		return ""
	}
	var rules []Block
	for _, b := range r.selected {
		if reusableRule(b) {
			// Ranks change with the number of ticket fields. Keep relative order.
			b.Rank = 0
			rules = append(rules, b)
		}
	}
	if len(rules) == 0 {
		return ""
	}
	b := r.Basis
	data, err := json.Marshal([]any{"work-rules/1", u.Scope, b.ProjectID, b.CompilerVersion, b.PolicyVersion, b.MemorySnapshot, b.MemoryCommit, rules})
	if err != nil {
		return ""
	}
	return fingerprint(string(data))[:32]
}

// Only coalesce identical fields of the same ticket revision. Keep both
// semantic labels, all distinct ACs and the full source envelope.
func displayBlocks(blocks []Block) []Block {
	out := make([]Block, 0, len(blocks))
	scopes := map[string]int{}
	for _, b := range blocks {
		if b.Group == "" && b.Authority == "requirement" && len(b.Refs) == 1 && b.Refs[0].Source == "hub" && b.Refs[0].Locator == b.ID {
			if b.Kind == "scope" && strings.HasSuffix(b.ID, "scope") {
				scopes[strings.TrimSuffix(b.ID, "scope")] = len(out)
			}
			if b.Kind == "description" && strings.HasSuffix(b.ID, "description") {
				if i, ok := scopes[strings.TrimSuffix(b.ID, "description")]; ok {
					a := &out[i]
					if a.Text == b.Text && a.State == b.State && a.Refs[0].Version == b.Refs[0].Version && a.Refs[0].ObjectID == b.Refs[0].ObjectID {
						a.ID += "+description"
						continue
					}
				}
			}
		}
		out = append(out, b)
	}
	return out
}
