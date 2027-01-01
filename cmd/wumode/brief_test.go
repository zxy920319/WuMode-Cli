package main

import (
	"encoding/json"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"strings"
	"testing"
)

func TestBriefReadOnly(t *testing.T) {
	for _, failure := range []string{"", "cross", "device", "revoke", "legacy"} {
		h := fixtureHub(t)
		h.failure = failure
		h.reply.LatestProgress = "Bearer sensitive-value"
		h.reply.ContextChanged = true
		b, err := readBrief(h.project, projectAccess{}, "OLD-17", h.call)
		if failure != "" {
			if err == nil {
				t.Fatal(failure)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(b)
		if strings.Contains(string(raw), "sensitive-value") || !strings.Contains(string(raw), "Requirements changed") {
			t.Fatal(string(raw))
		}
		if strings.Join(h.calls, ",") != "status/,manage/capabilities,context/,status/,manage/capabilities" {
			t.Fatal(h.calls)
		}
	}
}
func TestBriefProject(t *testing.T) {
	h := fixtureHub(t)
	call := func(action string, q remote.Request) (remote.Response, error) {
		r := remote.Response{Device: h.device, Session: h.session}
		switch action {
		case "manage":
			r.Context = wireJSON(capabilityCatalog{Protocol: 1, Workspace: h.workspace, Project: h.project, Actor: h.actor, Operations: map[string]capabilityOperation{"board.overview": {Status: "available", Entry: "overview", Target: "project"}}})
		case "overview":
			r.Context = wireJSON(map[string]any{"ID": h.project, "Goal": "Read only"})
		case "status":
			return h.call(action, q)
		default:
			t.Fatal(action)
		}
		return r, nil
	}
	b, err := readBrief(h.project, projectAccess{}, "", call)
	if err != nil || b.Verified["goal"] != "Read only" || len(b.Gaps) < 2 {
		t.Fatal(b, err)
	}
}

func TestImplementationBriefPreservesSchedulingAndAcceptance(t *testing.T) {
	for _, hold := range []string{"仅由前端 Session F 排期，当前暂缓。其他 Session 不接手。", "暂缓至 F 确认日历边界稳定或将其并入同一整改。"} {
		h := fixtureHub(t)
		var v packView
		if err := json.Unmarshal(h.reply.Context, &v); err != nil {
			t.Fatal(err)
		}
		def := &v.Ticket.Definition
		def.Description = strings.Repeat("背景", 150) + hold
		def.Scope = []string{"手机与网页"}
		def.Exclusions = []string{"禁止真实发送"}
		def.Acceptance[0].Text = "断网重试不得重复写入"
		v.Ticket.Definition.Goal = strings.Repeat("完整目标", 60)
		h.reply.Context = wireJSON(v)
		h.reply.State = "backlog"
		b, err := readBriefIntent(h.project, projectAccess{}, "OLD-17", "implement", h.call)
		if err != nil {
			t.Fatal(err)
		}
		var compact strings.Builder
		if err := compactBrief(wireJSON(b), &compact); err != nil {
			t.Fatal(err)
		}
		for _, data := range []string{string(wireJSON(b)), compact.String()} {
			for _, text := range []string{def.Description, def.Goal, def.Scope[0], def.Exclusions[0], def.Acceptance[0].Text, "Do not start from backlog"} {
				if !strings.Contains(data, text) {
					t.Fatalf("missing %q", text)
				}
			}
			if strings.Contains(data, "then compile-context") {
				t.Fatal("unconditional read chain")
			}
		}
	}
}

func TestBriefReusesOnlyThisRoutesOverview(t *testing.T) {
	h := fixtureHub(t)
	route := projectAccess{Project: h.project, Device: h.device}
	c := checkoutFile{ProjectKey: "OLD"}
	cached := remote.Response{Session: h.session, Device: h.device, Context: wireJSON(briefProject{h.project, "Test", "OLD"})}
	for _, reuse := range []bool{false, true} {
		calls := 0
		var previous *remote.Response
		if reuse {
			previous = &cached
		}
		call, err := checkedBriefCall(c, route, previous, func(action string, req remote.Request) (remote.Response, error) {
			if action == "overview" {
				calls++
				return cached, nil
			}
			return h.call(action, req)
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := briefOverview(h.project, call); err != nil {
			t.Fatal(err)
		}
		if reuse && calls != 0 || !reuse && calls != 1 {
			t.Fatalf("reused=%t, overview fetches=%d", reuse, calls)
		}
	}
	read, err := checkedBriefCall(c, route, &cached, func(string, remote.Request) (remote.Response, error) {
		drift := cached
		drift.Session = h.actor
		return drift, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := read("status", remote.Request{}); err != errDenied {
		t.Fatal("session changed without invalidating the overview")
	}
	c.ProjectKey = "OTHER"
	if _, err := checkedBriefCall(c, route, &cached, h.call); err != errAmbiguous {
		t.Fatal(err)
	}
	cached.Device = h.actor
	if _, err := checkedBriefCall(c, route, &cached, h.call); err != errDenied {
		t.Fatal(err)
	}
}
