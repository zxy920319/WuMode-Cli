package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"strings"
	"testing"
)

func TestFullReviewCannotAssertPriorRules(t *testing.T) {
	if err := workCommand([]string{"work", "--full", "--present", strings.Repeat("a", 32), "7"}, "", "", &bytes.Buffer{}); err != invalid {
		t.Fatal(err)
	}
}

func TestWorkStopsBeforeLoadingRules(t *testing.T) {
	h := fixtureHub(t)
	base := handoffFixture(t)
	call := func(action string, q remote.Request) (remote.Response, error) {
		if action == "context" && q.TicketKey == "OLD-18" {
			return remote.Response{}, coreHTTPError(404)
		}
		if action != "context" && action != "manage" && action != "status" {
			t.Fatal(action)
		}
		r, e := base(action, q)
		if action == "context" {
			r.State = "backlog"
			r.Context = bytes.ReplaceAll(r.Context, []byte("Read the current report list."), []byte("Session F 暂缓"))
		}
		return r, e
	}
	var buf bytes.Buffer
	err := reviewWork([]string{"OLD-17", "OLD-18"}, projectAccess{Project: h.project}, pack.WorkReuse{}, call, nil, &buf)
	if err != packExit(7) || !strings.Contains(buf.String(), "Session F 暂缓") || !strings.Contains(buf.String(), "AC-2") || !strings.Contains(buf.String(), "OLD-18") || strings.Contains(buf.String(), "--review") {
		t.Fatal(buf.String(), err)
	}
}

func TestWorkPinsNextStart(t *testing.T) {
	h := fixtureHub(t)
	base := handoffFixture(t)
	var initial remote.Response
	call := func(action string, q remote.Request) (remote.Response, error) {
		r, e := base(action, q)
		if action == "context" || action == "status" {
			var data map[string]any
			if json.Unmarshal(r.Context, &data) != nil {
				t.Fatal(action)
			}
			if action == "status" {
				data["project_scopes"] = map[string]bool{"read": true, "claim": true, "execution:start": true}
			} else {
				data["leaf"] = true
				data["ready"] = true
				data["ticket"].(map[string]any)["prepared"] = true
				initial = r
			}
			r.Context = wireJSON(data)
		}
		return r, e
	}
	var buf bytes.Buffer
	err := reviewWork([]string{"OLD-17"}, projectAccess{Project: h.project}, pack.WorkReuse{}, call, nil, &buf)
	if err != nil || strings.Contains(buf.String(), "--device") || !strings.Contains(buf.String(), "start OLD-17 --review "+reviewStamp(initial)) || !strings.Contains(buf.String(), "AC-2") {
		t.Fatal(err, buf.String())
	}
	var first struct {
		Review struct {
			RulesID string `json:"rules_id"`
		}
	}
	if json.Unmarshal(buf.Bytes(), &first) != nil || first.Review.RulesID == "" {
		t.Fatal("missing rule ID")
	}
	id := first.Review.RulesID
	buf.Reset()
	if err := reviewWork([]string{"OLD-17"}, projectAccess{Project: h.project}, pack.WorkReuse{Present: id}, call, nil, &buf); err != nil || !strings.Contains(buf.String(), `"rules_present":true`) || !strings.Contains(buf.String(), "AC-2") {
		t.Fatal("reuse", err, buf.String())
	}
	buf.Reset()
	stopped := func(action string, q remote.Request) (remote.Response, error) {
		r, err := call(action, q)
		if action == "context-facts" {
			r.Context = bytes.ReplaceAll(r.Context, []byte(`"stop":"unknown"`), []byte(`"stop":"owner_stop"`))
		}
		return r, err
	}
	if err := reviewWork([]string{"OLD-17"}, projectAccess{Project: h.project}, pack.WorkReuse{Present: id}, stopped, nil, &buf); err != nil ||
		strings.Contains(buf.String(), "--review") || strings.Contains(buf.String(), `"rules_present":true`) || !strings.Contains(buf.String(), "保持停止") {
		t.Fatal("offered start after owner stop", err, buf.String())
	}
	buf.Reset()
	reassigned := func(action string, q remote.Request) (remote.Response, error) {
		r, err := call(action, q)
		if action == "context" {
			r.Assigned = !r.Assigned
		}
		return r, err
	}
	if err := reviewWork([]string{"OLD-17"}, projectAccess{Project: h.project}, pack.WorkReuse{Present: id}, reassigned, nil, &buf); err != nil || strings.Contains(buf.String(), `"rules_present":true`) || !strings.Contains(buf.String(), "AC-2") {
		t.Fatal("assignment change reused old review", err, buf.String())
	}
	buf.Reset()
	deny := func(action string, q remote.Request) (remote.Response, error) {
		if action == "context" {
			return remote.Response{}, coreHTTPError(403)
		}
		return call(action, q)
	}
	if err := reviewWork([]string{"OLD-17"}, projectAccess{Project: h.project}, pack.WorkReuse{Present: id}, deny, nil, &buf); err == nil || buf.Len() != 0 {
		t.Fatal("released after revocation")
	}
	explicit := projectAccess{Device: initial.Device, Project: h.project, Explicit: true}
	if !strings.HasPrefix(reviewedStart(explicit, "OLD-17", initial), "wumode --device "+initial.Device.String()+" --project "+h.project.String()+" start OLD-17 --review ") {
		t.Fatal("explicit route lost")
	}
	original := reviewStamp(initial)
	initial.Version++
	if reviewStamp(initial) == original {
		t.Fatal("stale review")
	}
	initial.Version--
	initial.Session = uuid.New()
	if reviewStamp(initial) == original {
		t.Fatal("session changed")
	}
}

func TestWorkCharterReviewAfterSnapshotAck(t *testing.T) {
	h := fixtureHub(t)
	base := handoffFixture(t)
	execution := uuid.New()
	unacked, assigned := false, true
	call := func(action string, q remote.Request) (remote.Response, error) {
		r, err := base(action, q)
		switch action {
		case "context":
			r.State, r.Assigned, r.Execution, r.ContextChanged = "in_progress", assigned, &execution, unacked
			var data map[string]any
			if json.Unmarshal(r.Context, &data) != nil {
				t.Fatal(action)
			}
			data["leaf"], data["charter_changed_since_start"] = true, true
			data["ticket"].(map[string]any)["prepared"] = true
			r.Context = wireJSON(data)
		case "context-facts":
			var f pack.Facts
			if json.Unmarshal(r.Context, &f) != nil {
				t.Fatal(action)
			}
			f.State, f.Execution = "in_progress", execution.String()
			r.Context = wireJSON(f)
		case "evidence":
			var ledger map[string]any
			if json.Unmarshal(r.Evidence, &ledger) != nil {
				t.Fatal(action)
			}
			ledger["Steps"].([]any)[0].(map[string]any)["Execution"] = execution.String()
			observation := ledger["Observations"].([]any)[0].(map[string]any)["Observation"].(map[string]any)
			observation["Subject"].(map[string]any)["ExecutionID"] = execution.String()
			r.Evidence = wireJSON(ledger)
		}
		return r, err
	}
	read := func(u pack.WorkReuse) (string, error) {
		var buf bytes.Buffer
		err := reviewWork([]string{"OLD-17"}, projectAccess{Project: h.project}, u, call, nil, &buf)
		if strings.Contains(buf.String(), "--review") {
			t.Fatal("offered start on changed charter")
		}
		return buf.String(), err
	}
	first, err := read(pack.WorkReuse{})
	var result struct{ Review pack.WorkView }
	if err != nil || json.Unmarshal([]byte(first), &result) != nil || result.Review.RulesID == "" {
		t.Fatal(err, first)
	}
	u := pack.WorkReuse{Present: result.Review.RulesID}
	for _, o := range []pack.WorkReuse{{Full: true}, u} {
		s, err := read(o)
		if err != nil || !strings.Contains(s, "review/charter") || !strings.Contains(s, "AC-2") {
			t.Fatal(err, s)
		}
	}
	unacked = true
	if s, err := read(u); err == nil || !strings.Contains(s, "required_unavailable") {
		t.Fatal(err, s)
	}
	assigned, unacked = false, false
	if s, _ := read(u); !strings.Contains(s, "blocker") || strings.Contains(s, "review/charter") {
		t.Fatal(s)
	}
}

func TestVerifyReceiptAgainstReadback(t *testing.T) {
	id, snap, exec := uuid.New(), uuid.New(), uuid.New()
	before := remote.Response{Device: uuid.New(), Session: uuid.New(), TicketKey: "OLD-17", Ticket: &id, Snapshot: &snap, State: "todo", Version: 1, Assigned: true}
	receipt := before
	receipt.Assigned = false
	receipt.Version++
	receipt.State = "in_progress"
	receipt.Execution = &exec
	after := receipt
	after.Assigned = true
	if err := verifyReadback("start", before, receipt, after); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*remote.Response){
		func(r *remote.Response) { r.Session = uuid.New() }, func(r *remote.Response) { r.Device = uuid.New() },
		func(r *remote.Response) { r.Assigned = false }, func(r *remote.Response) { r.State = "blocked" },
		func(r *remote.Response) { r.Execution = nil }, func(r *remote.Response) { r.Version++ },
		func(r *remote.Response) { r.ContextChanged = true }, func(r *remote.Response) { r.Ticket = nil },
	} {
		bad := after
		change(&bad)
		if verifyReadback("start", before, receipt, bad) == nil {
			t.Fatal("accepted a different execution")
		}
	}
	if verifyReadback("complete", after, receipt, after) == nil {
		t.Fatal("false completion")
	}
	receipt.State = "done"
	receipt.Version++
	done := receipt
	done.Execution = nil
	if err := verifyReadback("complete", after, receipt, done); err != nil {
		t.Fatal(err)
	}
}
