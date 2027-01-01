package contextpack

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Present is an assertion by the caller that the complete prior work view
// remains in context. A digest is never proof of authority or a stored baseline.
type WorkReuse struct {
	Scope   string // bound by the caller to the current grant and session
	Present string
	Full    bool // explicit full review, never use a prior projection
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

// Only verified, versioned definition fields can be read from a still-visible
// earlier response. Always repeat local acceptance and all scope exclusions.
func heldDefinition(b Block) bool {
	if b.Group != "" || b.State != "" || b.Authority != "requirement" || len(b.Refs) != 1 {
		return false
	}
	ref := b.Refs[0]
	if ref.Source != "hub" || ref.Version == "" || ref.ObjectID == "" {
		return false
	}
	if ref.Locator != b.ID && !(b.Kind == "scope" && ref.Locator+"+description" == b.ID) {
		return false
	}
	switch b.Kind {
	case "scope", "description":
		return true
	case "goal", "acceptance":
		return strings.HasPrefix(b.ID, "ancestor/"+ref.ObjectID+"/")
	}
	return false
}

// A single handle covers all accepted tickets, including mixed projections.
// Fingerprint both the originals and the exact visible selection. A change to
// the document or its selection cannot reuse a handle from a different view.
func (u WorkReuse) rulesID(results []Result, displays [][]Block) string {
	if u.Scope == "" || u.Full {
		return ""
	}
	var ids []string
	for i, r := range results {
		var rules []Block
		var visible []string
		for _, b := range r.selected {
			if reusableRule(b) || b.Authority == "requirement" {
				// Ranks change with the number of ticket fields. Keep relative order.
				b.Rank = 0
				rules = append(rules, b)
			}
		}
		if len(rules) == 0 {
			return ""
		}
		for _, b := range displays[i] {
			if reusableRule(b) {
				visible = append(visible, b.ID, b.Text)
			}
		}
		b := r.Basis
		data, err := json.Marshal([]any{"work-rules/3", u.Scope, b.ProjectID, b.TicketID, b.SnapshotID, b.CompilerVersion, b.PolicyVersion, b.MemorySnapshot, b.MemoryCommit, rules, visible})
		if err != nil {
			return ""
		}
		ids = append(ids, fingerprint(string(data)))
	}
	return fingerprint(strings.Join(ids, ""))[:32]
}

// Only machine provenance in a verified Memory header is disposable. Never
// strip arbitrary front matter, scalar continuations, body text or policy.
var provenance = regexp.MustCompile(`(?m)^(?:(?:updated_at|  published_at): ['"]?[0-9T:Z.+-]{19,36}['"]?|  imported_sha256: [a-f0-9]{64}|  imported_from: [a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12})\r?\n`)

func compactProvenance(text string) string {
	if !strings.HasPrefix(text, "---\nschema_version: ") {
		return text
	}
	header, body, ok := strings.Cut(text, "\n---\n")
	if !ok || strings.TrimSpace(body) == "" || strings.ContainsAny(header, "|>") {
		return text
	}
	return provenance.ReplaceAllString(header+"\n", "") + "---\n" + body
}

// Only coalesce identical fields of the same ticket revision. Keep both
// semantic labels, all distinct ACs and the full source envelope.
func displayBlocks(blocks []Block) []Block {
	out := make([]Block, 0, len(blocks))
	scopes := map[string]int{}
	var excluded string
	for _, b := range blocks {
		if b.Group == "" && b.Authority == "requirement" && len(b.Refs) == 1 && b.Refs[0].Source == "hub" && b.Refs[0].Locator == b.ID {
			// Keep the ancestor's own label and version. The short reference
			// is meaningful only on a ticket that carries the same exclusion.
			if b.Kind == "out_of_scope" && b.State == "" && b.Refs[0].Version != "" {
				if b.ID == "excluded" {
					excluded = b.Text
				} else if excluded != "" && b.Text == excluded && b.ID == "ancestor/"+b.Refs[0].ObjectID+"/excluded" && len(b.Text) > len("同本票") {
					b.Text = "同本票"
				}
			}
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
