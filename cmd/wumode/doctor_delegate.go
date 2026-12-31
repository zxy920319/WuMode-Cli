package main

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"
)

type agentBinding struct {
	Revision uint32 `json:"revision"`
	Executor string `json:"executor"`
	Provider string `json:"provider"`
	Version  string `json:"version"`
}
type agentReceipt struct {
	agentBinding
	Calls int      `json:"calls"`
	Limit int      `json:"limit"`
	Tools []string `json:"tools"`
	Stop  string   `json:"process"`
}
type repairTurn struct {
	Revision  uint32   `json:"revision"`
	Attempt   string   `json:"attempt"`
	Inspected []string `json:"inspected,omitempty"`
}
type agentAnswer struct {
	agentBinding
	State string
	Scope string
	Call  struct {
		Tool  string
		Index *int
	}
}
type agentTransport func(uuid.UUID, *repairTurn) (agentAnswer, error)

func (t doctorTarget) askDeck(id uuid.UUID, turn *repairTurn) (agentAnswer, error) {
	var result agentAnswer
	host, release, err := verifiedDeck(deckInventory().Version)
	if err != nil {
		return result, err
	}
	defer release()
	var info struct {
		Protocol int
		Doctor   int `json:"doctor_protocol"`
		Reason   string
	}
	if deckInvoke(host, []string{"--local-client-info"}, nil, &info) != nil || info.Protocol != 1 || info.Doctor != 1 || info.Reason == "distribution" {
		return result, deckOld
	}
	query := deckRequest{Action: "repair_agent"}
	if turn != nil {
		query.Action = "repair_turn"
		query.Turn = turn
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if t.cancelled(id) {
					cancel()
					return
				}
			}
		}
	}()
	err = deckPipeContext(ctx, host, "--doctor-service", 125*time.Second, func(call deckCall) error {
		r, e := deckExchange(call, query)
		if e != nil {
			return e
		}
		return json.Unmarshal(r.Workspace, &result)
	})
	return result, err
}
func (a agentAnswer) authorized() bool {
	return a.State == "authorized" && a.Scope == "isolated_host_reference" && a.Revision > 0 && a.Executor == "Codex" && a.Provider == "OpenAI" && a.Version != ""
}
func (e repairEngine) stillAuthorized(j *repairJournal, p repairPlan) bool {
	if p.Grant == nil {
		return true
	}
	a, err := e.ask(j.Run.ID, nil)
	return err == nil && a.authorized() && a.agentBinding == *p.Grant
}
func (e repairEngine) delegate(j *repairJournal, item *repairItem, o doctorObservation) (repairPlan, error) {
	fail := func(state, reason string) (repairPlan, error) {
		item.State = state
		item.Reason = reason
		if e.target.cancelled(j.Run.ID) {
			item.State = "cancelled"
		}
		return repairPlan{}, nil
	}
	d := workspaceRepair{e.target}
	b, old, err := d.read()
	var pin workspacePin
	if err != nil || readProtected(d.pin(), &pin) != nil || pin.Path != d.path() || (pin.Profile != digestWorkspace(b) && pin.Last != digestWorkspace(b)) || o.Code != "UNRESOLVED" {
		return fail("blocked", "reference_not_authorized")
	}
	a, err := e.ask(j.Run.ID, nil)
	if err != nil {
		return fail("blocked", "check_deck_installation")
	}
	if !a.authorized() {
		return fail("authorization_required", "check_deck_repair_permission")
	}
	item.Executor = "Deck / Codex"
	receipt := &agentReceipt{agentBinding: a.agentBinding, Limit: 2}
	item.Agent = receipt
	turn := repairTurn{Revision: a.Revision, Attempt: "no_program"}
	switch item.ProgramResult {
	case "no_effect", "write_failed_or_receipt_lost":
		turn.Attempt = "program_failed"
	case "original_operation_not_verified":
		turn.Attempt = "verification_failed"
	}
	var names []string
	for receipt.Calls < receipt.Limit {
		if e.target.cancelled(j.Run.ID) {
			return fail("cancelled", "cancel_requested")
		}
		item.State = "consulting"
		receipt.Calls++
		receipt.Stop = "running"
		if err = e.persist(j); err != nil {
			return repairPlan{}, err
		}
		answer, err := e.ask(j.Run.ID, &turn)
		if err != nil {
			receipt.Stop = "exit_unconfirmed"
			return fail("blocked", "agent_unavailable_or_timeout")
		}
		receipt.Stop = "exited"
		if answer.agentBinding != a.agentBinding || e.target.cancelled(j.Run.ID) {
			return fail("blocked", "identity_changed")
		}
		switch answer.Call.Tool {
		case "inspect_folders":
			if receipt.Calls != 1 {
				return fail("blocked", "no_new_evidence")
			}
			receipt.Tools = append(receipt.Tools, "inspect_folders")
			names, turn.Inspected = d.inspect(pin)
			if len(names) == 0 {
				return fail("blocked", "no_candidates_in_scope")
			}
		case "set_folder":
			idx := answer.Call.Index
			if idx == nil || *idx < 0 || *idx >= len(names) || turn.Inspected[*idx] != "same_document" {
				return fail("blocked", "invalid_tool_argument")
			}
			current, states := d.inspect(pin)
			if !slices.Equal(names, current) || !slices.Equal(turn.Inspected, states) || d.probe("workspace.open").Code != "UNRESOLVED" {
				return fail("blocked", "candidates_changed")
			}
			matches := 0
			for _, state := range states {
				if state == "same_document" {
					matches++
				}
			}
			if matches != 1 {
				return fail("blocked", "ambiguous_destination")
			}
			plan := folderPlan(pin, b, old, names[*idx], &a.agentBinding)
			if prev, ok := j.Plans[item.Key]; ok && prev.Expected == plan.Expected {
				return fail("blocked", "no_new_evidence")
			}
			receipt.Tools = append(receipt.Tools, "set_folder")
			return plan, nil
		default:
			return fail("blocked", "no_new_evidence")
		}
	}
	return fail("blocked", "budget_exhausted")
}
