package main

import (
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

var briefFocus = map[string]string{
	"clarify":   "Consult guide clarify. Review published sources before asking about one consequential choice.",
	"overview":  "Confirm the current outcome, audience and applicable exceptions.",
	"idea":      "Use guide design-principles to compare options against the same constraint.",
	"implement": "Check the required behaviour and authorization boundary before editing.",
	"debug":     "Reproduce the failure. Compare reported progress with the current evidence.",
	"review":    "Use guide project-goals to check acceptance against published goals and exceptions.",
	"retro":     "Use guide empirical-research to check outcomes. Keep proposals separate from adopted rules.",
}

func briefOptions(a []string) (string, string, error) {
	if len(a) == 0 || a[0] != "brief" || len(a)%2 == 0 {
		return "", "", invalid
	}
	var key, intent string
	for i := 1; i < len(a); i += 2 {
		switch {
		case a[i] == "--ticket" && key == "" && ticketKeyPattern.MatchString(a[i+1]):
			key = strings.ToUpper(a[i+1])
		case a[i] == "--intent" && intent == "" && (briefFocus[a[i+1]] != "" || a[i+1] == "resume"):
			intent = a[i+1]
		default:
			return "", "", invalid
		}
	}
	if intent == "resume" && key == "" {
		return "", "", invalid
	}
	return key, intent, nil
}

type briefRule struct {
	Scope, Decision, Value, Exception string
	Overridable                       bool
	OverrideReason                    string `json:"override_reason"`
}
type briefObjective struct {
	Outcome, Phase, Period string
	Contributions          []struct {
		Subsystem, Change, Measure, Evidence string
		Baseline, Target                     *float64
	}
}
type briefGuidance struct {
	Shared              *sharedRef `json:"shared_charter"`
	Version             int
	Project             uuid.UUID `json:"project_id"`
	Revision            int64     `json:"project_revision"`
	Status, Description string
	Sources             []struct {
		ruleRef
		Format string
		Guide  *struct {
			Mission, Audience string
			Objective         *briefObjective
			Rules             []briefRule
		}
	}
	Conflicts []struct {
		Decision, Scope string
		Sources         []int
	}
	Review []int
	Ticket *struct {
		ID               uuid.UUID `json:"ticket_id"`
		Source           uuid.UUID `json:"source_ticket_id"`
		Comparison, Goal string
		Revision         int64 `json:"task_version"`
	}
}

// Project the identity only. A preview never retrieves or caches Memory text.
type sharedRef struct {
	Status   string `json:"status"`
	Document string `json:"document_id,omitempty"`
	Commit   string `json:"commit,omitempty"`
}

func (r sharedRef) valid() bool {
	switch r.Status {
	case "verified":
		_, err := hex.DecodeString(r.Commit)
		return (r.Document == charterID) && len(r.Commit) == 40 && err == nil
	case "not_visible", "index_changed", "unavailable", "unconfigured":
		return r.Document == "" && r.Commit == ""
	}
	return false
}

func (b *briefResult) addFoundations(w readerIdentity, call packCall, intent, description string) error {
	switch w.Foundations {
	case "", "unsupported":
		b.Gaps = append(b.Gaps, "Hub does not expose projects.foundations. Use current overview and context. Guidance unknown.")
		return nil
	case "available", "conditional":
	default:
		return errDenied
	}
	fields := b.Verified
	ticket, _ := fields["ticket_id"].(uuid.UUID)
	res, err := call("manage", remote.Request{Kind: "foundations", Ticket: ticket})
	if err != nil {
		return err
	}
	var v briefGuidance
	if res.Device != w.Device || res.Session != w.Session || json.Unmarshal(res.Context, &v) != nil || v.Project != w.Project || v.Version != 1 || v.Revision < 1 || v.Sources == nil {
		return errDenied
	}
	if ticket != uuid.Nil {
		if v.Ticket == nil || v.Ticket.ID != ticket || v.Ticket.Source == uuid.Nil {
			return errDenied
		}
		fresh, err := (packReader{identity: w, call: call}).Ticket("", ticket)
		if err != nil {
			return err
		}
		if fresh.Version != fields["row_version"] || *fresh.Snapshot != *fields["snapshot_id"].(*uuid.UUID) {
			return pack.Fail("source_changed")
		}
		if v.Ticket.Source == ticket && v.Ticket.Revision != fields["task_version"] {
			return pack.Fail("source_changed")
		}
		if v.Ticket.Source != ticket && v.Ticket.Goal != "" {
			fields["inherited_goal"] = summaryFields{"ticket": v.Ticket.Source, "version": v.Ticket.Revision, "text": b.text("inherited_goal", v.Ticket.Goal)}
		}
		switch v.Ticket.Comparison {
		case "clarify_contribution":
			b.Gaps = append(b.Gaps, "Clarify how this ticket contributes to the project outcome. Keep both goals.")
		case "unknown":
			b.Gaps = append(b.Gaps, "Goal alignment unknown.")
		case "same_text":
		default:
			return invalid
		}
	} else if v.Ticket != nil || v.Description != description {
		return pack.Fail("source_changed")
	}
	switch v.Status {
	case "available":
	case "unconfigured", "incomplete", "conflict":
		b.Gaps = append(b.Gaps, "Guidance "+v.Status+". Review affected decisions before acting.")
	default:
		return invalid
	}
	refs := []ruleRef{}
	rules := []summaryFields{}
	omitted := 0
	instruction := ""
	for i, s := range v.Sources {
		if s.Source == uuid.Nil || s.ID == uuid.Nil || s.Revision < 1 || !s.validScope() {
			return invalid
		}
		switch s.Kind {
		case "spec", "instruction":
			if s.Source != w.Project || s.Kind == "spec" && ticket == uuid.Nil || s.Kind == "instruction" && instruction != "" {
				return errDenied
			}
			if s.Kind == "instruction" {
				instruction = strconv.FormatInt(s.Revision, 10)
			}
			if ticket != uuid.Nil {
				found := false
				for _, ref := range fields["requirements"].([]summaryFields) {
					if ref["kind"] == s.Kind && ref["id"] == s.ID && ref["version"] == s.Revision {
						found = true
					}
				}
				if !found {
					return pack.Fail("source_changed")
				}
			}
		case "charter.inherited", "charter.local":
			if s.Adoption <= 0 {
				return invalid
			}
		default:
			return invalid
		}
		refs = append(refs, s.ruleRef)
		g := s.Guide
		if g == nil {
			continue
		}
		if s.Kind == "instruction" {
			if g.Mission != "" {
				fields["mission"] = b.text("mission", g.Mission)
			}
			if g.Audience != "" {
				fields["audience"] = b.text("audience", g.Audience)
			}
			if g.Objective != nil {
				fields["objective"] = b.projectObjective(g.Objective)
			}
		}
		for _, r := range g.Rules {
			if !relevantRule(intent, r.Decision) || len(rules) >= 4 || len([]rune(r.Value)) > 180 || len([]rune(r.Exception)) > 180 {
				omitted++
				continue
			}
			rule := summaryFields{"source": i, "scope": b.text("scope", r.Scope), "decision": b.text("decision", r.Decision), "value": b.text("rule", r.Value)}
			if r.Exception != "" {
				rule["exception"] = b.text("exception", r.Exception)
			}
			if r.Overridable {
				rule["overridable"] = true
			}
			if r.OverrideReason != "" {
				rule["override_reason"] = b.text("override_reason", r.OverrideReason)
			}
			rules = append(rules, rule)
		}
	}
	if ticket == uuid.Nil && fields["instruction_revision"] != instruction {
		return pack.Fail("source_changed")
	}
	if ticket != uuid.Nil && instruction == "" {
		for _, ref := range fields["requirements"].([]summaryFields) {
			if ref["kind"] == "instruction" {
				return pack.Fail("source_changed")
			}
		}
	}
	guidance := summaryFields{"status": v.Status, "project_revision": v.Revision, "sources": refs, "rules": rules}
	if r := v.Shared; r != nil {
		if !r.valid() {
			return invalid
		}
		guidance["shared_charter"] = *r
		if r.Status != "verified" && r.Status != "unconfigured" {
			b.Gaps = append(b.Gaps, "Shared charter "+r.Status+". Check memory local-charter before relying on it.")
		}
	}
	if omitted > 0 {
		guidance["omitted_rules"] = omitted
		b.Gaps = append(b.Gaps, "Read the complete sources before relying on this rule selection.")
	}
	if len(v.Review) > 0 {
		for _, idx := range v.Review {
			if idx < 0 || idx >= len(refs) {
				return invalid
			}
		}
		guidance["review_sources"] = v.Review
		b.Gaps = append(b.Gaps, "Review the referenced publications. Plain text and proposals are not applied here.")
	}
	conflicts := []summaryFields{}
	for _, c := range v.Conflicts {
		if len(c.Sources) != 2 {
			return invalid
		}
		for _, idx := range c.Sources {
			if idx < 0 || idx >= len(refs) {
				return invalid
			}
		}
		conflicts = append(conflicts, summaryFields{"decision": b.text("decision", c.Decision), "scope": b.text("scope", c.Scope), "sources": c.Sources})
	}
	if (len(conflicts) > 0) != (v.Status == "conflict") {
		return invalid
	}
	if len(conflicts) > 0 {
		guidance["conflicts"] = conflicts
	}
	fields["guidance"] = guidance
	fields["intent"] = intent
	b.Next = briefFocus[intent] + " " + b.Next
	return nil
}

func relevantRule(intent, decision string) bool {
	switch decision {
	case "verification":
		return intent != "overview"
	case "review":
		return intent == "review" || intent == "retro" || intent == "clarify"
	case "research":
		return intent == "idea" || intent == "debug" || intent == "retro"
	}
	return true
}

func (b *briefResult) projectObjective(o *briefObjective) summaryFields {
	x := summaryFields{"outcome": b.text("outcome", o.Outcome)}
	if o.Phase != "" {
		x["phase"] = b.text("phase", o.Phase)
	}
	if o.Period != "" {
		x["period"] = b.text("period", o.Period)
	}
	if len(o.Contributions) > 0 {
		c := o.Contributions[0]
		item := summaryFields{"subsystem": b.text("subsystem", c.Subsystem), "change": b.text("change", c.Change), "evidence": b.text("evidence", c.Evidence)}
		if c.Measure != "" {
			item["measure"], item["baseline"], item["target"] = b.text("measure", c.Measure), c.Baseline, c.Target
		}
		x["first_contribution"] = item
		if len(o.Contributions) > 1 {
			x["other_contributions"] = len(o.Contributions) - 1
		}
	}
	return x
}
