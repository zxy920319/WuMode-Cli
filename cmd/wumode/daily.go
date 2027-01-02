package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

var dailyOps = map[string]string{
	"ticket schedule": "board.task",
	"project create":  "projects.create_project", "ticket create": "board.task", "ticket edit": "board.task", "ticket move": "board.task",
	"calendar agenda": "calendar.personal.agenda", "inbox pending": "pending.list", "pr link": "workspace.link_pull",
	"assistant dispatch": "assistant.develop", "assistant history": "assistant.history",
	"waza list": "waza.list", "waza get": "waza.get", "waza save": "waza.save",
	"combo list": "combo.list", "combo get": "combo.get", "combo save": "combo.save",
}

type dailySession struct {
	route        projectAccess
	live         capabilityResult
	call         packCall
	sent         uuid.UUID
	pickup       func(remote.Response, uuid.UUID) projectPickup
	checkProject func(uuid.UUID, string, string, string) bool
}

func dailyCommand(args []string, dir, native string, in io.Reader, out io.Writer) error {
	a := packArgs(args)
	op := "history"
	var page remote.Request
	if a[0] == "history" {
		var err error
		page, err = historyQuery(a[1:])
		if err != nil {
			return err
		}
	} else {
		op = a[0] + " " + a[1]
	}
	d := dailySession{}
	run := func() (any, error) {
		p, route, err := packProfile(args, dir, native)
		if err != nil {
			return nil, err
		}
		var raw bytes.Buffer
		if err = routeCapabilities(p, route, &raw); err != nil {
			var fail struct{ Status string }
			if json.Unmarshal(raw.Bytes(), &fail) != nil || fail.Status == "" {
				return nil, err
			}
			return nil, capabilityError(fail.Status)
		}
		if json.Unmarshal(raw.Bytes(), &d.live) != nil || d.live.Session == uuid.Nil || d.live.Device == uuid.Nil {
			return nil, errDenied
		}
		d.route = route
		d.route.Project = d.live.Context.Project
		d.call = func(action string, q remote.Request) (remote.Response, error) {
			if q.Kind == "create_project" {
				return p.createWithRecovery(q, d.live.Device)
			}
			return p.call(action, q)
		}
		root := dir
		if route.Explicit {
			root = deviceDir(dir, d.live.Device)
		}
		d.pickup = func(r remote.Response, id uuid.UUID) projectPickup { return p.createdProject(root, r, id) }
		d.checkProject = func(id uuid.UUID, title, key, summary string) bool {
			target, err := threadProfile(productJoin(root, "projects", id.String()), native)
			if err != nil || target.Project != id || target.Origin != p.Origin {
				return false
			}
			route := projectAccess{Device: d.live.Device, Workspace: d.live.Context.Workspace, Project: id}
			who, err := checkReaderFor(id, route, target.call, "overview")
			if err != nil || who.Actor != d.live.Context.Actor {
				return false
			}
			view, err := target.call("overview", remote.Request{})
			var o struct {
				ID                     uuid.UUID
				Name, ProjectKey, Goal string
			}
			return err == nil && view.Session == who.Session && view.Device == who.Device && json.Unmarshal(view.Context, &o) == nil && o.ID == id && o.Name == title && o.ProjectKey == key && o.Goal == summary
		}
		if op == "history" {
			return d.historyPage(page)
		}
		return d.execute(op, a[2:], in)
	}
	reply, err := run()
	if err != nil {
		info := recoveryFor(op, err, d.sent != uuid.Nil)
		if d.sent != uuid.Nil {
			info.RequestID = &d.sent
		}
		if e := json.NewEncoder(out).Encode(info); e != nil {
			return e
		}
		return errors.New(info.Code)
	}
	return json.NewEncoder(out).Encode(reply)
}

func (d *dailySession) allow(key string) error {
	op, ok := d.live.Context.Operations[key]
	if !ok || op.Status == "unsupported" {
		return capabilityError("unsupported")
	}
	target := "project"
	if key == "projects.create_project" || key == "pending.list" || key == "calendar.personal.agenda" || strings.HasPrefix(key, "waza.") || strings.HasPrefix(key, "combo.") {
		target = "workspace"
	}
	if op.Target != target {
		return capabilityError("target_mismatch")
	}
	entry := "manage business " + key
	switch key {
	case "board.task":
		entry = "manage task"
	case "board.context":
		entry = "context"
	case "board.overview":
		entry = "overview"
	case "projects.create_project":
		entry = "manage create_project"
	default:
		if strings.HasPrefix(key, "waza.") || strings.HasPrefix(key, "combo.") {
			entry = "manage " + strings.ReplaceAll(key, ".", " ")
		}
	}
	if op.Status == "owner_required" {
		return capabilityError("owner_required")
	}
	if op.Entry != entry || op.Status != "available" && op.Status != "conditional" {
		return errDenied
	}
	return nil
}

func (d *dailySession) send(action string, q remote.Request) (remote.Response, error) {
	if q.Key != uuid.Nil {
		d.sent = q.Key
	}
	r, err := d.call(action, q)
	if err != nil {
		return remote.Response{}, err
	}
	if r.Device != d.live.Device || r.Session != d.live.Session {
		return remote.Response{}, capabilityError("target_mismatch")
	}
	return r, nil
}

func dailyInput(in io.Reader) ([]byte, error) {
	if in == nil {
		return nil, invalid
	}
	n := remote.RequestLimit("manage")
	data, err := io.ReadAll(io.LimitReader(in, n+1))
	if err != nil || int64(len(data)) > n {
		return nil, invalid
	}
	if _, err = businessFields(data); err != nil {
		return nil, invalid
	}
	return data, nil
}

func strictInput(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}

func (d *dailySession) execute(op string, args []string, in io.Reader) (any, error) {
	key := dailyOps[op]
	if err := d.allow(key); err != nil {
		return nil, err
	}
	if op == "ticket schedule" {
		return d.schedule(args)
	}
	if op == "calendar agenda" {
		if len(args) < 1 || len(args) > 2 {
			return nil, invalid
		}
		if _, err := time.Parse(time.DateOnly, args[0]); err != nil {
			return nil, invalid
		}
		days := 1
		if len(args) == 2 {
			n, e := strconv.Atoi(args[1])
			if e != nil || n < 1 || n > 42 {
				return nil, invalid
			}
			days = n
		}
		return d.businessRead(key, map[string]any{"From": args[0], "Days": days})
	}
	if len(args) != 0 {
		return nil, invalid
	}
	if op == "inbox pending" {
		return d.businessRead(key, struct{}{})
	}
	data, err := dailyInput(in)
	if err != nil {
		return nil, err
	}
	switch op {
	case "ticket create", "ticket edit", "ticket move":
		return d.ticket(op, data)
	case "project create":
		var v struct {
			ID                     uuid.UUID `json:"object_id"`
			Key                    uuid.UUID `json:"request_id"`
			Title, Source, Summary string
		}
		if strictInput(data, &v) != nil || v.ID == uuid.Nil || v.Key == uuid.Nil || strings.TrimSpace(v.Title) == "" || v.Source == "" {
			return nil, invalid
		}
		r, err := d.send("manage", remote.Request{Kind: "create_project", Object: v.ID, Key: v.Key, Title: v.Title, Source: v.Source, Summary: v.Summary})
		if err != nil {
			return nil, err
		}
		pickup := d.pickup(r, v.ID)
		if pickup.Project != v.ID {
			return nil, errReadback
		}
		verified := pickup.Status == "verified" && d.checkProject(v.ID, v.Title, v.Source, v.Summary)
		if pickup.Status == "verified" && !verified {
			pickup.Next = "Recheck the created project's overview and versions. Do not repeat creation."
		}
		return map[string]any{"project_access": pickup, "request_id": v.Key, "row_version": r.Version, "project_verified": verified}, nil
	case "pr link", "assistant dispatch", "assistant history":
		return d.businessAction(op, data)
	default:
		return d.prompt(key, data)
	}
}
