package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestHistoryEvents(t *testing.T) {
	for _, args := range []string{"--recent 26", "--search", "--since 2026", "--recent 2 --recent", "--type --expand", "--ticket 00000000-0000-0000-0000-000000000000", "--all"} {
		if _, err := historyQuery(strings.Fields(args)); err == nil {
			t.Fatal(args)
		}
	}
	q, err := historyQuery(strings.Fields("--recent 2 --ticket DEMO-3 --since 2026-01-01T10:00:00Z --type edit --search test --cursor opaque"))
	if err != nil || q.TicketKey != "DEMO-3" || q.HistoryPage != "events" || !bytes.Contains(q.Task, []byte("opaque")) {
		t.Fatal(q, err)
	}
	rig := newDailyRig(t)
	d := &rig.d
	calls := 0
	d.call = func(action string, in remote.Request) (remote.Response, error) {
		calls++
		if action != "history" || in.HistoryPage != "events" || in.Key != uuid.Nil {
			t.Fatal(action, in)
		}
		r := rig.reply
		r.Context = wireJSON(map[string]any{"project": d.live.Context.Project, "events": []int{}})
		if calls > 1 {
			r.Context = wireJSON(map[string]any{"project": uuid.New(), "events": []int{}})
		}
		return r, nil
	}
	if _, err = d.historyPage(q); err == nil || calls != 0 {
		t.Fatal("missing capability must not trigger a full history read")
	}
	d.live.Context.Operations["board.history_events"] = capabilityOperation{Status: "available", Entry: "history events", Target: "project"}
	if _, err = d.historyPage(q); err != nil {
		t.Fatal(err)
	}
	if _, err = d.historyPage(q); err == nil {
		t.Fatal("wrong project")
	}
}
func TestOwnerHTTPS(t *testing.T) {
	closed := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Origin") != "https://"+r.Host {
			t.Error("wrong principal")
		}
		if r.URL.Path == "/owner/login" {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "ephemeral", Path: "/", Secure: true})
			return
		}
		if _, err := r.Cookie("session"); err != nil {
			t.Error("cookie")
		}
		switch r.URL.Path {
		case "/owner/sessions":
			fmt.Fprint(w, `{"current":"sid","csrf":"session-only"}`)
		case "/owner/maintenance":
			fmt.Fprint(w, `{"checked_at":"2020-01-01T00:00:00Z","backup":"check_on_host","certificate":"unknown","secret":"sensitive"}`)
		case "/owner/revoke":
			closed = r.Header.Get("X-CSRF-Token") == "session-only" && r.Method == "POST"
		default:
			t.Error("unexpected route")
		}
	}))
	defer server.Close()
	p := profile{Origin: server.URL, Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	err := p.withOwner("fixture-only", func(send ownerCall) error {
		m, err := ownerAction("maintenance status", nil, send, nil)
		if err != nil {
			return err
		}
		raw := wireJSON(m)
		if bytes.Contains(raw, []byte("sensitive")) || !bytes.Contains(raw, []byte(`"stale":true`)) {
			t.Fatal(string(raw))
		}
		return ownerRequired
	})
	if !closed || !errors.Is(err, ownerRequired) {
		t.Fatal(closed, err)
	}
}
func TestOwnerGuard(t *testing.T) {
	ws, id := uuid.New(), uuid.New()
	input := wireJSON(map[string]any{"workspace_id": ws, "id": id, "revision": 5})
	allow := func(string) bool { return true }
	for _, mode := range []string{"reject", "stale", "ok", "lost", "unverified"} {
		t.Run(mode, func(t *testing.T) {
			reads, writes := 0, 0
			call := func(path string, data any) ([]byte, error) {
				if data != nil {
					writes++
					if path != "/owner/agent-access" || !bytes.Contains(wireJSON(data), []byte(`"Revision":5`)) {
						t.Fatal(path, data)
					}
					if mode == "lost" {
						return nil, errors.New("offline")
					}
					return nil, nil
				}
				reads++
				rev := 5
				rows := []any{map[string]any{"id": id, "manager": id, "label": "fixture"}}
				if mode == "stale" && reads > 1 {
					rev++
				}
				if writes > 0 && mode == "ok" {
					rev++
					rows = []any{}
				}
				return wireJSON(map[string]any{"workspace_id": ws, "revision": rev, "devices": rows}), nil
			}
			_, err := ownerAction("decision revoke", input, call, func(string) bool { return mode != "reject" })
			if (err == nil) != (mode == "ok") || writes > 1 || ((mode == "reject" || mode == "stale") && writes != 0) {
				t.Fatal(mode, err, writes)
			}
			if (mode == "lost" || mode == "unverified") && !errors.Is(err, unknownWrite) {
				t.Fatal(err)
			}
			if mode == "ok" {
				if _, err = ownerAction("decision revoke", input, call, allow); err == nil || writes != 1 {
					t.Fatal("replay")
				}
			}
		})
	}
}
func TestOwnerMessages(t *testing.T) {
	applied := 0
	call := func(path string, data any) ([]byte, error) {
		if data != nil {
			if path != msgPath+"state" {
				t.Fatal(path)
			}
			applied++
			return nil, nil
		}
		return wireJSON([]any{map[string]any{"id": "demo", "read": applied, "revision": 2, "state": "active", "project": "one", "title": "fixture", "message": "private"}}), nil
	}
	approve := func(string) bool { return true }
	for _, q := range []string{`{"id":"demo","project":"two","revision":2,"action":"read"}`, `{"id":"demo","project":"one","revision":1,"action":"read"}`, `{"id":"demo","project":"one","revision":2,"action":"respond","choice":"yes"}`} {
		if _, err := ownerAction("messages state", []byte(q), call, approve); err == nil || applied != 0 {
			t.Fatal(q, err)
		}
	}
	r, e := ownerAction("messages state", []byte(`{"id":"demo","project":"one","revision":2,"action":"read"}`), call, approve)
	if e != nil || applied != 1 || bytes.Contains(wireJSON(r), []byte("private")) {
		t.Fatal(e, r)
	}
	if r, e := ownerAction("messages unread", nil, call, nil); e != nil || string(wireJSON(r)) != "[]" {
		t.Fatal(e, r)
	}
}
func TestOwnerStorage(t *testing.T) {
	for _, mode := range []string{"decline", "offline", "changed", "lost", "success"} {
		applied := 0
		call := func(path string, data any) ([]byte, error) {
			if path != storagePath {
				t.Fatal(path)
			}
			if data != nil {
				v := data.(map[string]any)
				if v["action"] == "test" {
					if mode == "offline" {
						return nil, coreHTTPError(503)
					}
					if mode == "changed" {
						return []byte(`{"active":"a","revision":3,"proof":"token"}`), nil
					}
					return []byte(`{"active":"a","revision":2,"proof":"token","versions":3}`), nil
				}
				if v["proof"] != "token" {
					t.Fatal(v)
				}
				applied++
				if mode == "lost" {
					return nil, errors.New("lost")
				}
			}
			if applied > 0 {
				return []byte(`{"active":"b","revision":3,"available":true}`), nil
			}
			return []byte(`{"active":"a","revision":2}`), nil
		}
		r, e := ownerAction("storage apply", []byte(`{"target":"b","revision":2}`), call, func(string) bool { return mode != "decline" })
		if (e == nil) != (mode == "success") || applied > 1 || (applied != 0) != (mode == "success" || mode == "lost") || bytes.Contains(wireJSON(r), []byte("token")) {
			t.Fatal(mode, e, applied, r)
		}
	}
}
func TestDeckReadAndRecovery(t *testing.T) {
	request, e := deckInput("resources configure", strings.NewReader(`{"revision":0,"selection":"`+strings.Repeat("a", 64)+`"}`))
	raw, _ := json.Marshal(request)
	if e != nil || !bytes.Contains(raw, []byte(`"revision":0`)) {
		t.Fatal(e, string(raw))
	}
	for _, mode := range []string{"ok", "stale", "missing", "denied", "lost"} {
		n := 0
		call := func(q, out any) error {
			n++
			v := q.(deckRequest)
			r := deckReply{Epoch: 723, Code: "ok", State: "ready", Actions: []string{"workspace_trees"}}
			if mode == "missing" {
				r.Actions = nil
			}
			if n == 1 {
				if v.Epoch != 0 || v.Action != "start" {
					t.Fatal(v)
				}
			} else {
				if v.Epoch != 723 || v.Action != "workspace_trees" {
					t.Fatal(v)
				}
				r.Workspace = wireJSON(map[string]int{"items": 1})
				switch mode {
				case "stale":
					r.Epoch++
				case "denied":
					r.Code = "denied"
				case "lost":
					return deckUnavailable
				}
			}
			*out.(*deckReply) = r
			return nil
		}
		r, e := deckExchange(call, deckRequest{Action: "workspace_trees"})
		if (e == nil) != (mode == "ok") || e != nil && r.Workspace != nil || n > 2 || mode == "missing" && n != 1 {
			t.Fatal(mode, e, n)
		}
	}
	for op, b := range map[string]string{"storage scan": `{"path":"C:/"}`, "resources stop": `{"process":{"pid":50}}`, "resources configure": `{"revision":1,"endpoint":"other"}`, "storage space": `{"offset":100}`, "task context": `{"remote":true}`, "resources unload": `{"model":{"name":"x"}}`} {
		if _, err := deckInput(op, strings.NewReader(b)); err == nil {
			t.Fatal(op)
		}
	}
	if _, e := deckInput("resources stop", strings.NewReader(`{"process":{"pid":123,"birth":"1234"}}`)); e != nil {
		t.Fatal(e)
	}
}
func TestOwnerPreferences(t *testing.T) {
	for _, mode := range []string{"ok", "changed", "lost", "denied"} {
		before := []byte(`{"inbox":true}`)
		writes, reads := 0, 0
		call := func(path string, data any) ([]byte, error) {
			if path != msgPath+"preferences" {
				t.Fatal(path)
			}
			if data != nil {
				writes++
				before = wireJSON(data)
				if mode == "lost" {
					return nil, errors.New("connection lost")
				}
			} else {
				reads++
				if reads == 2 && mode == "changed" {
					return []byte(`{"inbox":false}`), nil
				}
			}
			return before, nil
		}
		_, e := ownerAction("messages configure", []byte(`{"expected":{"inbox":true},"settings":{"inbox":false}}`), call, func(string) bool { return mode != "denied" })
		if (e == nil) != (mode == "ok") || writes > 1 || ((writes == 1) != (mode == "ok" || mode == "lost")) || mode == "lost" && !errors.Is(e, unknownWrite) {
			t.Fatal(mode, e, writes)
		}
	}
}
func TestDeckTypedRequests(t *testing.T) {
	choice := "[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15]"
	for op, b := range map[string]string{
		"storage scan":    `{"choice":` + choice + "}",
		"storage verify":  `{"scan":13,"offset":50}`,
		"cleanup hold":    `{"scan":13,"entry":2,"choice":` + choice + "}",
		"cleanup restore": `{"hold":77,"choice":` + choice + "}",
		"cleanup cache":   `{"cache":"uv"}`,
		"task binding":    string(wireJSON(map[string]any{"agent": "codex", "project_id": uuid.New(), "workspace_id": uuid.New(), "device_id": uuid.New(), "operation": "board.overview", "use_device_flag": false})),
	} {
		q, e := deckInput(op, strings.NewReader(b))
		if e != nil || q.Action == "" || q.Epoch != 0 {
			t.Fatal(op, e)
		}
	}
	for op, b := range map[string]string{
		"cleanup hold":        `{"choice":` + choice + `,"entry":1}`,
		"cleanup cache-apply": `{"cache":"uv","program":"other"}`,
		"cleanup restore":     `{"hold":77,"path":"other"}`,
		"task binding":        `{"operation":"board.start"}`,
	} {
		if _, e := deckInput(op, strings.NewReader(b)); e == nil {
			t.Fatal(op)
		}
	}
}
func TestDeckStatusWithoutSession(t *testing.T) {
	var out bytes.Buffer
	if e := run([]string{"deck", "status"}, t.TempDir(), "", nil, &out); e != nil {
		t.Fatal(e)
	}
	var got struct{ Installation, Next string }
	if json.Unmarshal(out.Bytes(), &got) != nil || got.Installation == "" || got.Next == "" {
		t.Fatal(out.String())
	}
}
