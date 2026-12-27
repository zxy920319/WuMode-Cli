package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"io"
	"strings"
)

type roundInput struct {
	Key       uuid.UUID         `json:"request_id"`
	Execution uuid.UUID         `json:"execution_id"`
	Snapshot  uuid.UUID         `json:"snapshot_id"`
	Version   int64             `json:"row_version"`
	Summary   string            `json:"summary"`
	Evidence  map[string]string `json:"evidence"`
	Merges    []remote.Merge    `json:"merges"`
}

func (r roundInput) matches(v ticketView) bool {
	return r.Key != uuid.Nil && strings.TrimSpace(r.Summary) != "" && v.State == "in_progress" && v.Assigned && !v.ContextChanged && v.Execution != nil && *v.Execution == r.Execution && v.Snapshot != nil && *v.Snapshot == r.Snapshot && v.Version == r.Version
}

func (p profile) hookRead(c capabilityResult, v ticketView, kind string, input roundInput) (json.RawMessage, error) {
	op := c.Context.Operations["board."+kind]
	if op.Status != "available" && op.Status != "conditional" {
		return nil, fmt.Errorf("check Hub capabilities and access for %s", kind)
	}
	req := remote.Request{Kind: kind, Object: *v.Ticket}
	if kind == "delivery_gaps" {
		req.Object, req.Ticket = input.Key, *v.Ticket
		req.Summary, req.Version, req.Snapshot, req.Execution = input.Summary, input.Version, input.Snapshot, input.Execution
		req.Evidence, req.Merges = input.Evidence, input.Merges
	}
	res, err := p.call("manage", req)
	if err != nil {
		return nil, err
	}
	var ref struct {
		Ticket uuid.UUID `json:"ticket_id"`
	}
	if res.Session != c.Session || res.Device != c.Device || json.Unmarshal(res.Context, &ref) != nil || ref.Ticket != *v.Ticket {
		return nil, invalid
	}
	return res.Context, nil
}

// Host events are hints. Only an explicit start --apply, report or complete
// may mutate a named ticket. Never infer authorization from a Stop event.
func ticketHook(p profile, device uuid.UUID, dir, native string, args []string, in io.Reader, out io.Writer) error {
	apply := len(args) == 3 && args[0] == "start" && args[2] == "--apply"
	if len(args) != 2 && !apply {
		return invalid
	}
	action, key := args[0], args[1]
	var input roundInput
	switch action {
	case "start":
	case "stop", "report", "complete":
		if in == nil {
			return invalid
		}
		max := remote.RequestLimit("complete")
		data, err := io.ReadAll(io.LimitReader(in, max+1))
		if err != nil || int64(len(data)) > max {
			return invalid
		}
		if _, err = businessFields(data); err != nil {
			return invalid
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil {
			return invalid
		}
	default:
		return invalid
	}
	var buf bytes.Buffer
	if err := queryCapabilities(p, device, &buf); err != nil {
		return err
	}
	var c capabilityResult
	if json.Unmarshal(buf.Bytes(), &c) != nil {
		return invalid
	}
	read := func() (ticketView, error) {
		v, err := readTicket(p, key)
		if err != nil {
			return v, err
		}
		if v.Ticket == nil || v.Snapshot == nil || v.Session != c.Session || v.Device != c.Device || !strings.EqualFold(v.TicketKey, key) {
			return v, invalid
		}
		return v, nil
	}
	v, err := read()
	if err != nil {
		return err
	}
	emit := func(state string, v ticketView, detail any) error {
		return json.NewEncoder(out).Encode(lifecycleResult(state, v, detail))
	}
	if action == "start" {
		raw, err := p.hookRead(c, v, "requirement_view", input)
		if err != nil {
			return err
		}
		var chain struct {
			Schema            int `json:"schema_version"`
			Effective, Review []uuid.UUID
			Candidates        map[string]string
		}
		if json.Unmarshal(raw, &chain) != nil || chain.Schema != 1 {
			return invalid
		}
		detail := map[string]any{"requirements": raw, "latest_progress": v.LatestProgress}
		if len(chain.Effective) != 1 || chain.Effective[0] != *v.Ticket || len(chain.Review) > 0 {
			return emit("review_requirements", v, detail)
		}
		if !apply {
			return emit("preview", v, detail)
		}
		if v.ContextChanged {
			return emit("review_context", v, detail)
		}
		if v.Assigned && v.State == "in_progress" && v.Execution != nil {
			return emit("active", v, detail)
		}
		if v.State == "blocked" && v.Assigned && v.Execution != nil {
			_, err = writeTicket(p, dir, native, "resume", v, remote.Request{Execution: *v.Execution, Summary: "Explicitly authorized resume"}, false)
		} else {
			if v.State != "todo" || v.Continuable != nil {
				return emit("check_ownership", v, detail)
			}
			fresh, e := read()
			if e != nil {
				return e
			}
			if fresh.Version != v.Version || *fresh.Snapshot != *v.Snapshot || *fresh.Ticket != *v.Ticket {
				return emit("review_context", fresh, detail)
			}
			err = startTicket(p, dir, native, lifecycleFlags{Key: key}, io.Discard)
		}
		if err != nil {
			return err
		}
		started, err := read()
		if err != nil {
			return err
		}
		if !started.Assigned || started.Execution == nil || started.State != "in_progress" || started.ContextChanged || *started.Ticket != *v.Ticket {
			return fmt.Errorf("start unconfirmed, check current execution")
		}
		d := started.Requirements.Ticket.Definition
		if d.Goal == "" && d.GoalSource == "" {
			detail["hint"] = "No Goal recorded. Use only confirmed intent."
		}
		return emit("started", started, detail)
	}
	gaps, err := p.hookRead(c, v, "delivery_gaps", input)
	if err != nil {
		return err
	}
	if action == "complete" && v.State == "done" {
		var receipt struct {
			Match bool `json:"matching_completion_receipt"`
		}
		if json.Unmarshal(gaps, &receipt) != nil || !receipt.Match {
			return fmt.Errorf("ticket already done without a matching receipt. Check history")
		}
		return emit("reconciled", v, gaps)
	}
	if action == "stop" || v.State == "done" {
		return emit("inspect", v, gaps)
	}
	if !input.matches(v) {
		return fmt.Errorf("stale or unauthorized execution, reread context and history")
	}
	req := remote.Request{Ticket: *v.Ticket, Execution: input.Execution, Key: input.Key, Version: input.Version, Snapshot: input.Snapshot, Summary: input.Summary, Evidence: input.Evidence}
	if action == "complete" {
		var preview struct {
			Missing []string
			State   string
		}
		if json.Unmarshal(gaps, &preview) != nil || preview.Missing == nil || preview.State != v.State {
			return invalid
		}
		if len(preview.Missing) != 0 {
			if err := emit("incomplete", v, gaps); err != nil {
				return err
			}
			return fmt.Errorf("resolve missing evidence before completion")
		}
		req.Merges = input.Merges
	} else if len(input.Merges) > 0 {
		return fmt.Errorf("include PR references in report summary, use merges only for stop or complete")
	}
	result, err := p.call(action, req)
	if err != nil {
		return fmt.Errorf("%w: reconcile execution %s and request %s before retry", err, input.Execution, input.Key)
	}
	after, err := read()
	if err != nil {
		return fmt.Errorf("request %s sent, read back before retry: %w", input.Key, err)
	}
	if result.Session != c.Session || result.Device != c.Device || *after.Ticket != *v.Ticket || action == "complete" && (after.State != "done" || result.State != "done" || result.Execution == nil || *result.Execution != input.Execution) || action == "report" && (!after.Assigned || after.Execution == nil || *after.Execution != input.Execution || after.LatestProgress != input.Summary) {
		return fmt.Errorf("reconcile request %s in history", input.Key)
	}
	rememberExecution(dir, native, p, after.Response)
	return emit(action, after, map[string]any{"request_id": input.Key, "execution_id": input.Execution})
}
