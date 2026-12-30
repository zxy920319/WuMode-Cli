package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type dailyRig struct {
	d       dailySession
	reply   remote.Response
	ticket  dailyTicket
	writes  []remote.Request
	handler func(remote.Request) (remote.Response, error)
}

func newDailyRig(t *testing.T) *dailyRig {
	t.Helper()
	id, snapshot := uuid.New(), uuid.New()
	s := &dailyRig{ticket: dailyTicket{ID: id, Project: uuid.New(), Title: "original", Tags: []string{"keep"}}, reply: remote.Response{Device: uuid.New(), Session: uuid.New(), Ticket: &id, TicketKey: "DEMO-17", State: "todo", Version: 4, Snapshot: &snapshot}}
	s.ticket.Definition.Description = "original description"
	ops := map[string]capabilityOperation{}
	for k, v := range map[string]string{"board.task": "manage task", "board.context": "context", "board.overview": "overview", "projects.create_project": "manage create_project", "combo.save": "manage combo save", "combo.get": "manage combo get", "waza.get": "manage waza get", "waza.save": "manage waza save"} {
		ops[k] = capabilityOperation{Entry: v, Status: "conditional"}
	}
	for _, k := range strings.Fields("assistant.develop assistant.history workspace.link_pull workspace.pull_links calendar.personal.agenda pending.list") {
		ops[k] = capabilityOperation{Entry: "manage business " + k, Status: "conditional"}
	}
	for k, op := range ops {
		op.Target = "project"
		switch k {
		case "pending.list", "calendar.personal.agenda", "projects.create_project", "waza.get", "waza.save", "combo.get", "combo.save":
			op.Target = "workspace"
		}
		ops[k] = op
	}
	s.d.live = capabilityResult{Device: s.reply.Device, Session: s.reply.Session, Context: capabilityCatalog{Operations: ops, Project: s.ticket.Project}}
	s.d.call = func(action string, q remote.Request) (remote.Response, error) {
		r := s.reply
		switch action {
		case "context":
			r.Context = wireJSON(map[string]any{"ticket": s.ticket})
			return r, nil
		case "overview":
			r.Context = wireJSON(map[string]any{"ID": s.ticket.Project, "Repository": map[string]any{"id": 7, "name": "org/repo", "branch": "main", "revision": 2}})
			return r, nil
		case "manage":
			if q.Key != uuid.Nil {
				s.writes = append(s.writes, q)
			}
			if s.handler == nil {
				t.Fatalf("unexpected call %s", q.Kind)
			}
			return s.handler(q)
		default:
			t.Fatal(action)
		}
		return r, invalid
	}
	return s
}

func (s *dailyRig) run(op string, q any) (any, error) {
	return s.d.execute(op, nil, bytes.NewReader(wireJSON(q)))
}

func TestDailyTicket(t *testing.T) {
	for _, op := range []string{"ticket create", "ticket edit", "ticket move"} {
		t.Run(op, func(t *testing.T) {
			s := newDailyRig(t)
			key := uuid.New()
			data := map[string]any{"object_id": s.ticket.ID, "request_id": key, "title": "revised", "row_version": 4}
			if op == "ticket create" {
				delete(data, "row_version")
				s.ticket.Tags = nil
				s.ticket.Definition.Description = ""
			}
			if op == "ticket move" {
				delete(data, "title")
				data["parent"] = nil
				s.ticket.Parent = uuid.New()
			}
			s.handler = func(q remote.Request) (remote.Response, error) {
				if q.Key != key || q.Object != s.ticket.ID || q.Kind != "task" {
					t.Fatal(q)
				}
				if op == "ticket move" {
					if string(q.Task) != `{"Move":true,"Parent":null}` {
						t.Fatal(string(q.Task))
					}
					s.ticket.Parent = uuid.Nil
				} else {
					if op == "ticket edit" && (!bytes.Contains(q.Task, []byte("original description")) || !bytes.Contains(q.Task, []byte("keep"))) {
						t.Fatal("data lost")
					}
					s.ticket.Title = "revised"
				}
				s.reply.Version++
				return s.reply, nil
			}
			if _, err := s.run(op, data); err != nil || len(s.writes) != 1 {
				t.Fatal(err)
			}
			if op != "ticket create" {
				if _, err := s.run(op, data); err != coreHTTPError(409) || len(s.writes) != 1 {
					t.Fatal("stale edit", err)
				}
			}
		})
	}
}

func TestDailyRefusals(t *testing.T) {
	for _, reason := range []string{"project", "owner", "changed", "cross-session", "missing", "reopen", "stale"} {
		s := newDailyRig(t)
		q := map[string]any{"request_id": uuid.New(), "object_id": s.ticket.ID, "row_version": 4, "title": "test"}
		switch reason {
		case "project":
			s.ticket.Project = uuid.New()
		case "owner":
			s.d.live.Context.Operations["board.task"] = capabilityOperation{Target: "project", Status: "owner_required"}
		case "missing":
			delete(s.d.live.Context.Operations, "board.context")
		case "changed":
			s.reply.ContextChanged = true
		case "cross-session":
			s.reply.Session = uuid.New()
		case "stale":
			q["row_version"] = 3
		case "reopen":
			q["reopen"] = true
		}
		if _, err := s.run("ticket edit", q); err == nil || len(s.writes) != 0 {
			t.Fatal(reason, err)
		}
	}
}

func TestDailyLostWrite(t *testing.T) {
	s := newDailyRig(t)
	key := uuid.New()
	q := map[string]any{"object_id": s.ticket.ID, "request_id": key, "title": s.ticket.Title, "description": s.ticket.Definition.Description, "tags": s.ticket.Tags}
	unique := map[uuid.UUID]string{}
	s.handler = func(r remote.Request) (remote.Response, error) {
		if raw, ok := unique[r.Key]; ok {
			if raw != string(r.Task) {
				t.Fatal("changed replay")
			}
			return s.reply, nil
		}
		unique[r.Key] = string(r.Task)
		return remote.Response{}, errCoreConnection
	}
	if _, err := s.run("ticket create", q); !errors.Is(err, errCoreConnection) || len(s.writes) != 1 || s.d.sent != key {
		t.Fatal(err)
	}
	if _, err := s.run("ticket create", q); err != nil || len(unique) != 1 {
		t.Fatal(err)
	}
}

func TestDailyProjectAndPR(t *testing.T) {
	s := newDailyRig(t)
	id, key := uuid.New(), uuid.New()
	s.handler = func(r remote.Request) (remote.Response, error) {
		if r.Key != key || r.Object != id || r.Source != "DEMO" {
			t.Fatal(r)
		}
		return s.reply, nil
	}
	s.d.pickup = func(r remote.Response, p uuid.UUID) projectPickup {
		return projectPickup{Project: p, Status: "pending"}
	}
	v, err := s.run("project create", map[string]any{"object_id": id, "request_id": key, "title": "Demo", "source": "DEMO"})
	if err != nil || !bytes.Contains(wireJSON(v), []byte("pending")) {
		t.Fatal(err)
	}
	s.d.pickup = func(r remote.Response, p uuid.UUID) projectPickup {
		return projectPickup{Project: p, Status: "verified"}
	}
	s.d.checkProject = func(p uuid.UUID, title, code, summary string) bool {
		return p == id && code == "DEMO" && title == "Demo"
	}
	v, err = s.run("project create", map[string]any{"object_id": id, "request_id": key, "title": "Demo", "source": "DEMO"})
	if err != nil || !bytes.Contains(wireJSON(v), []byte(`"project_verified":true`)) {
		t.Fatal(err)
	}
	s = newDailyRig(t)
	input := map[string]any{"TicketID": s.ticket.ID, "ID": id, "Body": "https://github.com/wrong/repo/pull/21"}
	data := map[string]any{"request_id": key, "input": input}
	if _, err = s.run("pr link", data); err == nil || len(s.writes) != 0 {
		t.Fatal(err)
	}
	input["Body"] = "https://github.com/org/repo/pull/21"
	s.handler = func(q remote.Request) (remote.Response, error) {
		r := s.reply
		if q.Key == uuid.Nil {
			r.Context = wireJSON(map[string]any{"links": []any{map[string]any{"project_id": s.ticket.Project, "ticket_id": s.ticket.ID, "request_id": id, "github_id": 7, "binding_revision": 2, "pr": 21, "target": "main", "head": strings.Repeat("a", 40)}}})
		}
		return r, nil
	}
	if _, err = s.run("pr link", data); err != nil || len(s.writes) != 1 {
		t.Fatal(err)
	}
}

func TestDailyPrompts(t *testing.T) {
	for _, lib := range []string{"waza", "combo"} {
		s := newDailyRig(t)
		id, a, b := uuid.New(), uuid.New(), uuid.New()
		data := map[string]any{"request_id": uuid.New(), "id": id, "title": "prompt", "version": 1}
		if lib == "waza" {
			data["body"] = "exact\ntext"
		} else {
			data["steps"] = []uuid.UUID{a, b}
		}
		s.handler = func(q remote.Request) (remote.Response, error) {
			r := s.reply
			reply := map[string]any{"id": id, "title": "prompt", "version": 2}
			if lib == "waza" {
				reply["body"] = "exact\ntext"
			} else {
				reply["steps"] = []any{map[string]any{"id": a}, map[string]any{"id": b}}
			}
			r.Context = wireJSON(reply)
			return r, nil
		}
		if _, err := s.run(lib+" save", data); err != nil {
			t.Fatal(err)
		}
		if lib == "combo" {
			data["steps"] = []uuid.UUID{b, a}
			if _, err := s.run("combo save", data); !errors.Is(err, errReadback) {
				t.Fatal("missed order change")
			}
		}
	}
}

func TestDailyDispatch(t *testing.T) {
	s := newDailyRig(t)
	key, device := uuid.New(), uuid.New()
	q := map[string]any{"request_id": key, "input": map[string]any{"TicketID": s.ticket.ID, "TicketVersion": 4, "SnapshotID": s.reply.Snapshot, "Agent": "codex", "DeviceID": device, "LeaseID": uuid.New(), "ConfirmCodex": true, "context_mode": "normal"}}
	s.handler = func(req remote.Request) (remote.Response, error) {
		r := s.reply
		if req.Key != uuid.Nil {
			if req.Key != key || !bytes.Contains(req.Task, []byte(`"ConfirmCodex":true`)) {
				t.Fatal("dropped confirmation")
			}
			r.Context = wireJSON(map[string]any{"requestId": key, "state": "queued"})
		} else {
			r.Context = wireJSON(map[string]any{"dispatch": map[string]any{"id": key, "device": device, "snapshot": s.reply.Snapshot, "agent": "codex", "context_binding": map[string]string{"mode": "normal"}, "state": "running"}})
		}
		return r, nil
	}
	result, err := s.run("assistant dispatch", q)
	if err != nil || !bytes.Contains(wireJSON(result), []byte("running")) {
		t.Fatal(result, err)
	}
	s.reply.Version++
	if _, err = s.run("assistant dispatch", q); err != coreHTTPError(409) || len(s.writes) != 1 {
		t.Fatal(err)
	}
}
