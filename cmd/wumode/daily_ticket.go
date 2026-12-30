package main

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type ticketChange struct {
	ID                                        uuid.UUID `json:"object_id"`
	Key                                       uuid.UUID `json:"request_id"`
	Version                                   int64     `json:"row_version"`
	Title, Description, Goal, Priority, State *string
	Tags                                      []string
	Parent                                    *uuid.UUID
}
type dailyTicket struct {
	ID              uuid.UUID
	Project         uuid.UUID `json:"project_id"`
	Parent          uuid.UUID `json:"board_parent"`
	Title, Priority string
	Tags            []string
	Definition      struct{ Goal, Description string }
}

func (d *dailySession) readTicket(id uuid.UUID) (remote.Response, dailyTicket, error) {
	var view struct{ Ticket dailyTicket }
	r, err := d.send("context", remote.Request{Ticket: id})
	if err != nil {
		return r, view.Ticket, err
	}
	if r.Ticket == nil || *r.Ticket != id || r.Version <= 0 || json.Unmarshal(r.Context, &view) != nil || view.Ticket.ID != id || view.Ticket.Project != d.live.Context.Project {
		return r, dailyTicket{}, errDenied
	}
	return r, view.Ticket, nil
}

func (d *dailySession) ticket(op string, data []byte) (any, error) {
	var q ticketChange
	if strictInput(data, &q) != nil || q.ID == uuid.Nil || q.Key == uuid.Nil || q.Parent != nil && (*q.Parent == q.ID || *q.Parent == uuid.Nil) {
		return nil, invalid
	}
	if err := d.allow("board.context"); err != nil {
		return nil, err
	}
	fields, _ := businessFields(data)
	var expected dailyTicket
	task := map[string]any{}
	switch op {
	case "ticket create":
		if q.Version != 0 || q.Title == nil {
			return nil, invalid
		}
		expected.Tags = []string{}
		if q.Parent != nil {
			task["Move"] = true
			task["Parent"] = q.Parent
			expected.Parent = *q.Parent
		}
	case "ticket edit", "ticket move":
		if q.Version <= 0 {
			return nil, invalid
		}
		if op == "ticket move" {
			if len(fields) != 4 || fields["parent"] == nil {
				return nil, invalid
			}
			task["Move"] = true
			task["Parent"] = q.Parent
		} else if fields["parent"] != nil || q.Title == nil && q.Description == nil && q.Goal == nil && q.Priority == nil && q.Tags == nil && q.State == nil {
			return nil, invalid
		}
		before, t, err := d.readTicket(q.ID)
		if err != nil {
			return nil, err
		}
		if before.Version != q.Version || before.ContextChanged {
			return nil, coreHTTPError(409)
		}
		expected = t
		if op == "ticket move" {
			expected.Parent = uuid.Nil
			if q.Parent != nil {
				expected.Parent = *q.Parent
			}
		}
	}
	if q.Parent != nil {
		parent, _, err := d.readTicket(*q.Parent)
		if err != nil {
			return nil, err
		}
		if parent.State == "done" || parent.State == "cancelled" {
			return nil, errConfirmation
		}
	}
	if op != "ticket move" {
		if q.Title != nil {
			expected.Title = strings.TrimSpace(*q.Title)
		}
		if expected.Title == "" {
			return nil, invalid
		}
		if q.Tags != nil {
			expected.Tags = q.Tags
		}
		if expected.Tags == nil {
			expected.Tags = []string{}
		}
		if q.Description != nil {
			expected.Definition.Description = *q.Description
		}
		if q.Priority != nil {
			expected.Priority = *q.Priority
		}
		if q.Goal != nil {
			task["Goal"] = *q.Goal
			expected.Definition.Goal = strings.TrimSpace(*q.Goal)
		}
		if q.State != nil {
			if *q.State != "backlog" && *q.State != "todo" {
				return nil, invalid
			}
			task["State"] = *q.State
		}
		task["Title"] = expected.Title
		task["Tags"] = expected.Tags
		task["Priority"] = expected.Priority
		task["Description"] = expected.Definition.Description
	}
	raw, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	receipt, err := d.send("manage", remote.Request{Kind: "task", Object: q.ID, Key: q.Key, Version: q.Version, Task: raw})
	if err != nil {
		return nil, err
	}
	if receipt.Ticket == nil || *receipt.Ticket != q.ID || receipt.Version <= q.Version || receipt.TicketKey == "" {
		return nil, errReadback
	}
	r, t, err := d.readTicket(q.ID)
	if err != nil {
		return nil, errReadback
	}
	if r.Version != receipt.Version || r.TicketKey != receipt.TicketKey || t.Parent != expected.Parent || q.State != nil && r.State != *q.State {
		return nil, errReadback
	}
	if op != "ticket move" && (t.Title != expected.Title || !slices.Equal(t.Tags, expected.Tags) || t.Definition.Description != expected.Definition.Description || t.Definition.Goal != expected.Definition.Goal || expected.Priority != "" && t.Priority != expected.Priority) {
		return nil, errReadback
	}
	return map[string]any{"project_id": t.Project, "ticket_id": q.ID, "ticket_key": r.TicketKey, "parent": t.Parent, "row_version": r.Version, "state": r.State, "context_changed": r.ContextChanged, "request_id": q.Key, "verified": true}, nil
}
