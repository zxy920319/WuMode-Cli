package main

import (
	"encoding/json"
	"io"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type suggestionRow struct {
	Key        string `json:"key"`
	Version    int64  `json:"row_version"`
	Dependents int    `json:"visible_dependents"`
	Reason     string `json:"reason"`
	Checks     string `json:"checks,omitempty"`
}
type suggestion struct {
	Project    uuid.UUID       `json:"project_id"`
	Total      int             `json:"visible_total"`
	Partial    bool            `json:"limited"`
	Action     string          `json:"action"`
	Choice     string          `json:"choice,omitempty"`
	Candidates []suggestionRow `json:"candidates"`
	Basis      summaryFields   `json:"basis"`
	Limits     []string        `json:"limits"`
	Guide      string          `json:"guide"`
}

func checkTrend(row, ledger remote.Response) (string, error) {
	if _, err := outcomeVersion(row, ledger); err != nil {
		return "", err
	}
	type check struct {
		ID          string
		Observation struct {
			Dimension, Outcome, SupersedesID string
			ObservedAt                       time.Time
		}
	}
	var data struct{ Observations []check }
	if json.Unmarshal(ledger.Evidence, &data) != nil {
		return "", invalid
	}
	var checks []check
	excluded := map[string]bool{}
	for _, v := range data.Observations {
		if v.Observation.Dimension == "checks" {
			excluded[v.Observation.SupersedesID] = true
		}
	}
	for _, v := range data.Observations {
		if v.Observation.Dimension == "checks" && !excluded[v.ID] && !v.Observation.ObservedAt.IsZero() {
			checks = append(checks, v)
		}
	}
	sort.SliceStable(checks, func(i, j int) bool { return checks[i].Observation.ObservedAt.After(checks[j].Observation.ObservedAt) })
	if len(checks) == 0 {
		return "unknown", nil
	}
	if checks[0].Observation.Outcome == "fail" {
		if len(checks) > 1 && checks[0].ID != checks[1].ID && checks[1].Observation.Outcome == "fail" && checks[0].Observation.ObservedAt.After(checks[1].Observation.ObservedAt) {
			return "repeated_failure", nil
		}
		return "failed", nil
	}
	if checks[0].Observation.Outcome == "pass" {
		return "last_record_passed", nil
	}
	return "unknown", nil
}

// Stable ties preserve board order. A dependent is a reference, never proof
// that completing this one item satisfies all remaining prerequisites.
func (s *suggestion) choose(conflict bool) {
	s.Action = "wait"
	s.Guide = "planning"
	if conflict {
		s.Action = "review_rules"
		s.Guide = "design-principles"
		return
	}
	best := -1
	for _, r := range s.Candidates {
		if r.Reason == "investigate" && best < 0 && s.Choice == "" {
			s.Action = "investigate"
			s.Choice = r.Key
			s.Guide = "empirical-research"
		}
		if r.Reason == "ready_for_review" && r.Dependents > best {
			best = r.Dependents
			s.Choice = r.Key
			s.Action = "inspect"
			s.Guide = "planning"
		}
	}
}

func suggestNext(project uuid.UUID, route projectAccess, call packCall, out io.Writer) error {
	who, err := checkReaderFor(project, route, call, "history")
	if err != nil {
		return err
	}
	if !who.Overview || !who.Context {
		return errDenied
	}
	brief, err := loadCheckedBrief(who, "overview", "", "overview", call)
	if err != nil {
		return err
	}
	history, err := call("history", remote.Request{})
	if err != nil {
		return err
	}
	var source struct {
		Project struct{ ID uuid.UUID }
		Tasks   []struct {
			Key, State   string
			Archived     bool
			Dependencies map[string]string `json:"dependency_keys"`
		}
	}
	if history.Session != who.Session || history.Device != who.Device || json.Unmarshal(history.Context, &source) != nil || source.Project.ID != project || source.Tasks == nil {
		return errDenied
	}
	board, err := summarizeNext(project, history.Context)
	if err != nil {
		return err
	}
	deps := map[string]int{}
	for _, t := range source.Tasks {
		if !t.Archived && t.State != "done" && t.State != "cancelled" {
			for _, k := range t.Dependencies {
				deps[k]++
			}
		}
	}
	s := suggestion{Project: project, Total: board.Total, Basis: summaryFields{}, Candidates: []suggestionRow{}, Limits: []string{
		"Visible history only. Compare ready candidates by dependent count, then board order. Other blockers may remain.",
		"Owner, capacity and permission to act are unconfirmed. Recheck the current identity, context, ownership and dependencies before any action.",
	}}
	for _, field := range []string{"goal", "objective", "instruction_revision", "guidance"} {
		if val, ok := brief.Verified[field]; ok {
			s.Basis[field] = val
		}
	}
	guidance, _ := s.Basis["guidance"].(summaryFields)
	if guidance != nil {
		s.Limits = append(s.Limits, brief.Gaps...)
	}
	if guidance == nil {
		s.Limits = append(s.Limits, "Published rules unavailable. Check project instructions.")
	}
	if !who.Ledger {
		s.Limits = append(s.Limits, "Check history unavailable.")
	}
	reader := packReader{identity: who, call: call}
	reads := 0
	for _, t := range board.Tickets {
		if len(s.Candidates) >= 8 || reads >= 4 {
			break
		}
		if !ticketKeyPattern.MatchString(t.Key) {
			return invalid
		}
		r := suggestionRow{Key: t.Key, Version: t.Version, Dependents: deps[t.Key], Reason: "blocked"}
		switch t.State {
		case "in_progress":
			r.Reason = "already_in_progress"
		case "todo", "backlog":
			id, e := uuid.Parse(t.ID)
			if e != nil || id == uuid.Nil {
				return invalid
			}
			row, e := reader.Ticket("", id)
			if e != nil {
				return e
			}
			reads++
			var info struct {
				Ready, Leaf bool
				Ticket      struct {
					Project uuid.UUID `json:"project_id"`
					ID      uuid.UUID
				}
			}
			if row.TicketKey != t.Key || json.Unmarshal(row.Context, &info) != nil || info.Ticket.Project != project || info.Ticket.ID != id {
				return errDenied
			}
			switch {
			case row.Version != t.Version || row.State != t.State || row.ContextChanged:
				r.Reason = "source_changed"
			case row.Execution != nil || row.Busy || row.Assigned:
				r.Reason = "existing_assignment_or_run"
			case !info.Leaf:
				r.Reason = "group"
			case !info.Ready:
				r.Reason = "prerequisites"
			default:
				r.Reason = "ready_for_review"
				if who.Ledger {
					ledger, e := reader.factRead("evidence", row, uuid.Nil)
					if e != nil {
						return e
					}
					r.Checks, e = checkTrend(row, ledger)
					if e != nil {
						return e
					}
					if r.Checks == "repeated_failure" || r.Checks == "failed" {
						r.Reason = "investigate"
					}
				}
			}
		}
		s.Candidates = append(s.Candidates, r)
	}
	s.Partial = board.Total > len(s.Candidates)
	if s.Partial {
		s.Limits = append(s.Limits, "Sample truncated at eight rows or four ticket reads.")
	}
	s.choose(guidance["status"] == "conflict")
	after, err := checkReaderFor(project, route, call, "history")
	if err != nil {
		return err
	}
	if after != who {
		return errDenied
	}
	return json.NewEncoder(out).Encode(s)
}
