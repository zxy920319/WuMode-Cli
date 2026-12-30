package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func (d *dailySession) businessRead(op string, input any) (remote.Response, error) {
	if err := d.allow(op); err != nil {
		return remote.Response{}, err
	}
	data, err := json.Marshal(map[string]any{"input": input})
	if err != nil {
		return remote.Response{}, err
	}
	req, err := businessRequest([]string{op}, bytes.NewReader(data))
	if err != nil {
		return remote.Response{}, err
	}
	r, err := d.send("manage", req)
	if err != nil {
		return remote.Response{}, err
	}
	if !json.Valid(r.Context) {
		return remote.Response{}, invalid
	}
	return r, nil
}

type dispatchInput struct {
	ID, TicketID, DeviceID, LeaseID, SnapshotID uuid.UUID
	TicketVersion                               int64
	Body, Agent                                 string
	Mode                                        string `json:"context_mode"`
	PermitMerge                                 bool   `json:"permitProjectMerge"`
}

func (d *dailySession) businessAction(op string, data []byte) (any, error) {
	var q struct{ Input dispatchInput }
	if json.Unmarshal(data, &q) != nil || q.Input.TicketID == uuid.Nil {
		return nil, invalid
	}
	v := q.Input
	req, err := businessRequest([]string{dailyOps[op]}, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if op == "assistant history" {
		if req.Key != uuid.Nil {
			return nil, invalid
		}
		return d.send("manage", req)
	}
	if req.Key == uuid.Nil || v.PermitMerge {
		return nil, invalid
	}
	if err = d.allow("board.context"); err != nil {
		return nil, err
	}
	ticket, _, err := d.readTicket(v.TicketID)
	if err != nil {
		return nil, err
	}
	if ticket.ContextChanged {
		return nil, coreHTTPError(409)
	}
	if op == "pr link" {
		return d.linkPull(req, v)
	}
	if err = d.allow("assistant.history"); err != nil {
		return nil, err
	}
	if v.DeviceID == uuid.Nil || v.LeaseID == uuid.Nil || v.Agent == "" || !slices.Contains([]string{"normal", "clean", "native"}, v.Mode) {
		return nil, invalid
	}
	if ticket.Snapshot == nil || *ticket.Snapshot != v.SnapshotID || ticket.Version != v.TicketVersion {
		return nil, coreHTTPError(409)
	}
	receipt, err := d.send("manage", req)
	if err != nil {
		return nil, err
	}
	var accepted struct{ RequestID uuid.UUID }
	if json.Unmarshal(receipt.Context, &accepted) != nil || accepted.RequestID != req.Key {
		return nil, errReadback
	}
	history, err := d.businessRead("assistant.history", map[string]any{"TicketID": v.TicketID})
	if err != nil {
		return nil, errReadback
	}
	var result struct {
		Dispatch struct {
			ID, Device, Snapshot uuid.UUID
			Agent, State         string
			Binding              struct{ Mode string } `json:"context_binding"`
			Effective            string                `json:"effective_mode"`
		}
	}
	if json.Unmarshal(history.Context, &result) != nil {
		return nil, errReadback
	}
	job := result.Dispatch
	if job.ID != req.Key || job.Device != v.DeviceID || job.Snapshot != v.SnapshotID || job.Agent != v.Agent || job.Binding.Mode != v.Mode || job.Effective != "" && job.Effective != v.Mode || job.State == "" {
		return nil, errReadback
	}
	return map[string]any{"request_id": req.Key, "ticket_id": v.TicketID, "device": job.Device, "agent": job.Agent, "state": job.State, "context_mode": job.Binding.Mode, "effective_mode": job.Effective, "next": "Check assistant history for the latest result and evidence."}, nil
}

func (d *dailySession) linkPull(req remote.Request, v dispatchInput) (any, error) {
	if err := d.allow("workspace.pull_links"); err != nil {
		return nil, err
	}
	if err := d.allow("board.overview"); err != nil {
		return nil, err
	}
	r, err := d.send("overview", remote.Request{})
	if err != nil {
		return nil, err
	}
	var project struct {
		ID         uuid.UUID
		Repository struct {
			ID           int64
			Name, Branch string
			Revision     int64
		}
	}
	if json.Unmarshal(r.Context, &project) != nil || project.ID != d.live.Context.Project || project.Repository.ID <= 0 {
		return nil, errDenied
	}
	repo := project.Repository
	prefix := "https://github.com/" + repo.Name + "/pull/"
	number, err := strconv.ParseInt(strings.TrimPrefix(v.Body, prefix), 10, 64)
	if err != nil || number <= 0 || v.Body != prefix+strconv.FormatInt(number, 10) || v.ID == uuid.Nil {
		return nil, invalid
	}
	if _, err = d.send("manage", req); err != nil {
		return nil, err
	}
	read, err := d.businessRead("workspace.pull_links", struct{}{})
	if err != nil {
		return nil, errReadback
	}
	var links struct {
		Links []struct {
			Project      uuid.UUID `json:"project_id"`
			Ticket       uuid.UUID `json:"ticket_id"`
			ID           uuid.UUID `json:"request_id"`
			Repo         int64     `json:"github_id"`
			Revision     int64     `json:"binding_revision"`
			PR           int64
			Target, Head string
		}
	}
	if json.Unmarshal(read.Context, &links) != nil {
		return nil, errReadback
	}
	for _, l := range links.Links {
		if l.Project == project.ID && l.Ticket == v.TicketID && l.ID == v.ID && l.Repo == repo.ID && l.Revision == repo.Revision && l.PR == number && l.Head != "" && l.Target == repo.Branch {
			return map[string]any{"request_id": req.Key, "ticket_id": l.Ticket, "pr": l.PR, "head": l.Head, "target": l.Target, "linked": true}, nil
		}
	}
	return nil, errReadback
}

func (d *dailySession) prompt(key string, data []byte) (any, error) {
	library, verb, _ := strings.Cut(key, ".")
	var p struct {
		ID                 uuid.UUID
		Request            uuid.UUID `json:"request_id"`
		Version            int64
		Offset             int
		Query, Title, Body string
		Steps              []uuid.UUID
	}
	if strictInput(data, &p) != nil || p.Offset < 0 || p.Version < 0 {
		return nil, invalid
	}
	task := map[string]any{"kind": verb}
	switch verb {
	case "list", "get":
		if p.Request != uuid.Nil || p.Version != 0 || p.Title != "" || p.Body != "" || p.Steps != nil {
			return nil, invalid
		}
		if verb == "get" {
			if p.ID == uuid.Nil || p.Query != "" || p.Offset != 0 {
				return nil, invalid
			}
			task["id"] = p.ID
		} else {
			if p.ID != uuid.Nil {
				return nil, invalid
			}
			task["query"] = p.Query
			task["offset"] = p.Offset
		}
	case "save":
		if p.ID == uuid.Nil || p.Request == uuid.Nil || p.Offset != 0 || p.Query != "" || strings.TrimSpace(p.Title) == "" {
			return nil, invalid
		}
		if err := d.allow(library + ".get"); err != nil {
			return nil, err
		}
		task["id"] = p.ID
		task["version"] = p.Version
		task["title"] = strings.TrimSpace(p.Title)
		if library == "combo" {
			if len(p.Steps) == 0 || p.Body != "" || slices.Contains(p.Steps, uuid.Nil) {
				return nil, invalid
			}
			task["steps"] = p.Steps
		} else {
			if strings.TrimSpace(p.Body) == "" || p.Steps != nil {
				return nil, invalid
			}
			task["body"] = p.Body
		}
	default:
		return nil, invalid
	}
	raw, err := json.Marshal(task)
	if err != nil {
		return nil, invalid
	}
	r, err := d.send("manage", remote.Request{Kind: library, Key: p.Request, Task: raw})
	if err != nil {
		return nil, err
	}
	if verb != "save" {
		return r, nil
	}
	get, _ := json.Marshal(map[string]any{"kind": "get", "id": p.ID})
	r, err = d.send("manage", remote.Request{Kind: library, Task: get})
	if err != nil {
		return nil, errReadback
	}
	var actual struct {
		ID          uuid.UUID
		Version     int64
		Title, Body string
		Steps       []struct{ ID uuid.UUID }
	}
	if json.Unmarshal(r.Context, &actual) != nil || actual.ID != p.ID || actual.Version != p.Version+1 || actual.Title != strings.TrimSpace(p.Title) || actual.Body != p.Body || len(actual.Steps) != len(p.Steps) {
		return nil, errReadback
	}
	for i, s := range actual.Steps {
		if s.ID != p.Steps[i] {
			return nil, errReadback
		}
	}
	return map[string]any{"id": p.ID, "version": actual.Version, "request_id": p.Request, "verified": true}, nil
}
