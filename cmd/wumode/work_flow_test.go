package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Reuse the compiler's wire fixture. The second leaf must stay blocked,
// including after a cancelled read, a planning conflict and a retry.
type workFlow struct {
	base                              packCall
	planned, denied, claimed, started bool
	writes                            []string
}

func (f *workFlow) call(action string, q remote.Request) (remote.Response, error) {
	if action == "overview" {
		r, e := f.base("status", remote.Request{})
		var s capabilityCatalog
		json.Unmarshal(r.Context, &s)
		r.Context = wireJSON(briefProject{ID: s.Project, ProjectKey: "OLD", Name: "Demo"})
		return r, e
	}
	if action == "claim" || action == "start" || action == "manage" && q.Kind == "task" {
		if q.Key == uuid.Nil {
			return remote.Response{}, invalid
		}
		if action == "manage" {
			var task struct{ State, Title, Description string }
			if f.planned || f.denied || q.Version != 6 || json.Unmarshal(q.Task, &task) != nil || task.State != "todo" || task.Title != "Count the reports" || task.Description != "Read the current report list." {
				return remote.Response{}, invalid
			}
			f.planned = true
		} else if action == "claim" && f.planned {
			f.claimed = true
		} else if action == "start" && f.claimed {
			f.started = true
		} else {
			return remote.Response{}, invalid
		}
		f.writes = append(f.writes, action)
		return f.call("context", remote.Request{TicketKey: "OLD-017"})
	}
	second := q.TicketKey == "OLD-026"
	if action == "context" && q.TicketKey != "" {
		q.TicketKey = "OLD-17"
	}
	r, e := f.base(action, q)
	if e != nil {
		return r, e
	}
	switch action {
	case "status":
		var s map[string]any
		json.Unmarshal(r.Context, &s)
		s["project_scopes"] = map[string]bool{"read": true, "claim": true, "execution:start": true, "plan:write": !f.denied}
		r.Context = wireJSON(s)
	case "manage":
		var c capabilityCatalog
		json.Unmarshal(r.Context, &c)
		c.Operations["board.task"] = capabilityOperation{Entry: "manage task", Target: "project", Status: "available"}
		r.Context = wireJSON(c)
	case "context":
		r.TicketKey = "OLD-017"
		var v map[string]any
		json.Unmarshal(r.Context, &v)
		t := v["ticket"].(map[string]any)
		t["prepared"], t["type"] = true, "general"
		v["leaf"], v["ready"] = true, f.planned
		if second {
			id := uuid.MustParse("00000000-0000-4000-8000-000000000026")
			r.TicketKey, r.Ticket, t["id"], r.State = "OLD-026", &id, id, "blocked"
		} else if !f.planned {
			r.State = "backlog"
			r.Version--
		} else if f.claimed {
			r.Assigned = true
			r.Version++
			if f.started {
				id := uuid.MustParse("00000000-0000-4000-8000-000000000019")
				r.Execution = &id
				r.State = "in_progress"
				r.Version++
			}
		}
		r.Context = wireJSON(v)
	case "evidence":
		r.TicketKey = "OLD-017"
		r.Evidence = bytes.ReplaceAll(r.Evidence, []byte("OLD-17"), []byte(r.TicketKey))
	}
	return r, nil
}

func TestWorkExecutionFlow(t *testing.T) {
	f := workFlow{base: handoffFixture(t)}
	caps, _ := f.call("manage", remote.Request{Kind: "capabilities"})
	d := dailySession{call: f.call, live: capabilityResult{Session: caps.Session, Device: caps.Device}}
	json.Unmarshal(caps.Context, &d.live.Context)
	d.route = projectAccess{Device: caps.Device, Explicit: true, Project: d.live.Context.Project}
	keys := []string{"OLD-017", "OLD-026"}
	var out bytes.Buffer
	read := func() {
		out.Reset()
		if err := reviewWork(keys, d.route, pack.WorkReuse{}, f.call, nil, &out); err != nil {
			t.Fatal(err, out.String())
		}
		if !strings.Contains(out.String(), "OLD-026") || !strings.Contains(out.String(), "AC-2") {
			t.Fatal("lost blocker or acceptance")
		}
	}
	read()
	cancelled := out.String()
	read()
	if out.String() != cancelled || len(f.writes) > 0 {
		t.Fatal("read retry drift")
	}
	var reply struct {
		Stopped []struct {
			Command string `json:"schedule_if_authorized"`
		}
	}
	json.Unmarshal(out.Bytes(), &reply)
	if len(reply.Stopped) != 2 || reply.Stopped[1].Command != "" || !strings.HasPrefix(reply.Stopped[0].Command, routePrefix(d.route)+" ticket schedule OLD-017 ") {
		t.Fatal(out.String())
	}
	args := strings.Fields(strings.TrimPrefix(reply.Stopped[0].Command, routePrefix(d.route)+" ticket schedule "))
	run := func(a []string) (any, error) { return d.execute("ticket schedule", a, nil) }
	f.denied = true
	read()
	if strings.Contains(out.String(), "schedule_if_authorized") {
		t.Fatal("offered denied action")
	}
	if _, err := run(args); err != errDenied {
		t.Fatal("revocation", err)
	}
	f.denied = false
	if _, err := run([]string{args[0], args[1], strings.Repeat("0", 24)}); err != coreHTTPError(409) || len(f.writes) != 0 {
		t.Fatal("stale review", err)
	}
	receipt, err := run(args)
	if err != nil || !strings.Contains(string(wireJSON(receipt)), routePrefix(d.route)+" work OLD-017") {
		t.Fatal(err, receipt)
	}
	if _, err = run(args); err != coreHTTPError(409) || len(f.writes) != 1 {
		t.Fatal("duplicate", err)
	}
	read()
	if !strings.Contains(out.String(), "start OLD-017 --review") || strings.Contains(out.String(), "start OLD-026") {
		t.Fatal(out.String())
	}
	n := utf8.RuneCountInString(cancelled)*2 + utf8.RuneCount(wireJSON(receipt)) + utf8.RuneCount(out.Bytes())
	t.Logf("two reads + schedule + mixed review: %d characters, writes %v", n, f.writes)
	if n > 3900 {
		t.Fatal("workflow output budget exceeded")
	}
}

func TestWorkInventoryBudget(t *testing.T) {
	home := t.TempDir()
	if err := skillCommand(home, []string{"sync"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	var full, short bytes.Buffer
	if err := skillCommand(home, []string{"status", "--full"}, &full); err != nil {
		t.Fatal(err)
	}
	if err := skillCommand(home, []string{"status"}, &short); err != nil {
		t.Fatal(err)
	}
	if short.Len() > 128 || !strings.Contains(short.String(), `"current":true`) || !strings.Contains(full.String(), "installed_sha256") {
		t.Fatal(short.String())
	}
	t.Logf("current inventory: %d -> %d characters", full.Len(), short.Len())
	if err := os.WriteFile(home+"/.agents/skills/wumode-tasks/SKILL.md", []byte("private marker"), 0600); err != nil {
		t.Fatal(err)
	}
	short.Reset()
	if err := skillCommand(home, []string{"status"}, &short); err != nil {
		t.Fatal(err)
	}
	var report skillReport
	if json.Unmarshal(short.Bytes(), &report) != nil || report.Current || len(report.Files) != 1 || report.Files[0].Status != "custom" || strings.Contains(short.String(), "private marker") {
		t.Fatal(short.String())
	}
}

func TestWorkExecutionRecovery(t *testing.T) {
	for _, op := range []string{"work", "claim", "start", "ticket edit", "ticket move", "ticket schedule"} {
		info := recoveryFor(op, invalid, false)
		if info.Code != "invalid_input" || info.Retryable || !strings.Contains(info.Next, "work ") {
			t.Fatal(info)
		}
	}
	info := recoveryFor("ticket schedule", errReadback, true)
	if info.Code != "write_unknown" || info.Retryable || !strings.Contains(info.Next, "Read back") {
		t.Fatal(info)
	}
	var out bytes.Buffer
	if err := run([]string{"--errors", "json", "work"}, "", uuid.NewString(), nil, &out); err == nil || !strings.Contains(out.String(), "--project SLUG") {
		t.Fatal(err, out.String())
	}
}

func TestWorkExecutionCheckout(t *testing.T) {
	f := workFlow{base: handoffFixture(t), planned: true}
	project := fixtureHub(t).project
	root := t.TempDir()
	t.Chdir(root)
	git := func(args ...string) {
		t.Helper()
		if _, err := gitOutput(root, args...); err != nil {
			t.Fatal(args, err)
		}
	}
	git("init", "-b", "topic")
	git("remote", "add", "origin", "https://github.com/example/demo.git")
	git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "fixture")
	call := func(action string, q remote.Request) (remote.Response, error) {
		r, err := f.call(action, q)
		switch action {
		case "overview":
			r.Context = wireJSON(map[string]any{"Repository": map[string]any{"name": "example/demo", "id": 1, "branch": "main"}})
		case "context":
			r.Context = bytes.ReplaceAll(r.Context, []byte(`"type":"general"`), []byte(`"type":"code"`))
		}
		return r, err
	}
	check := func(dirty bool) {
		t.Helper()
		var b bytes.Buffer
		if err := reviewWork([]string{"OLD-017"}, projectAccess{Project: project}, pack.WorkReuse{}, call, nil, &b); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(b.String(), "checkout_before_start") != dirty || strings.Contains(b.String(), "private-file") || strings.Contains(b.String(), root) || len(f.writes) > 0 {
			t.Fatal(b.String())
		}
		if dirty && !strings.Contains(b.String(), "git branch --list") {
			t.Fatal("missing bounded lookup")
		}
	}
	check(false)
	if err := os.WriteFile("private-file", []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	check(true)
	if _, err := os.Stat("private-file"); err != nil {
		t.Fatal(err)
	}
}
