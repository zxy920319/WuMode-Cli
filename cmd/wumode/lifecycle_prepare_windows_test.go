package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestStartNewCreatesDraftThenPrepareAndStart(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device, ticketID, session := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	key := "WI-90"
	var mu sync.Mutex
	prepared, assigned := false, false
	state, version, snapshot := "todo", int64(1), uuid.New()
	var execution uuid.UUID
	writes := []string{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		var in remote.Request
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		context := func() remote.Response {
			id, snap := ticketID, snapshot
			out := remote.Response{Session: session, Device: device, Ticket: &id, TicketKey: key,
				State: state, Version: version, Snapshot: &snap, Assigned: assigned}
			if execution != uuid.Nil {
				id := execution
				out.Execution = &id
			}
			out.Context, _ = json.Marshal(map[string]any{
				"ready": prepared, "leaf": true,
				"ticket": map[string]any{
					"title": "Draft", "type": "general", "prepared": prepared, "tags": []string{},
					"definition": map[string]any{"acceptance": []any{}},
				},
			})
			return out
		}
		switch r.URL.Path[len(remote.Prefix):] {
		case "context":
			_ = json.NewEncoder(w).Encode(context())
		case "manage":
			var task struct {
				Description string `json:"Description"`
				Plan        *struct {
					Prepared bool     `json:"Prepared"`
					Criteria []string `json:"Criteria"`
				} `json:"Plan"`
			}
			if json.Unmarshal(in.Task, &task) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if task.Plan != nil && task.Plan.Prepared {
				if task.Description == "" || len(task.Plan.Criteria) == 0 {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				writes = append(writes, "prepare")
				prepared, version = true, version+1
			}
			out := context()
			out.TicketKey = key
			_ = json.NewEncoder(w).Encode(out)
		case "claim":
			if !prepared {
				w.WriteHeader(http.StatusConflict)
				return
			}
			writes = append(writes, "claim")
			assigned, version = true, version+1
			_ = json.NewEncoder(w).Encode(context())
		case "start":
			if !assigned {
				w.WriteHeader(http.StatusConflict)
				return
			}
			writes = append(writes, "start")
			execution, state, version = uuid.New(), "in_progress", version+1
			_ = json.NewEncoder(w).Encode(context())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	if err := save(devicePath(dir), profile{
		Origin: server.URL, Project: project, Token: "fixture",
		Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}),
	}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"--project", project.String(), "start", "--new", "Draft"}, dir, native, nil, &out); err != nil {
		t.Fatalf("create: %v\n%s", err, out.String())
	}
	if !bytes.Contains(out.Bytes(), []byte(`"action":"created"`)) || !bytes.Contains(out.Bytes(), []byte("ticket-rubric")) || assigned {
		t.Fatalf("unexpected create result: %s", out.String())
	}
	if len(writes) != 0 {
		t.Fatalf("draft auto-start happened: %v", writes)
	}
	plan := `{"description":"Complete the draft outcome","criteria":["Outcome is verified"],"scope":["local change"]}`
	out.Reset()
	if err := run([]string{"--project", project.String(), "prepare", key}, dir, native, strings.NewReader(plan), &out); err != nil {
		t.Fatalf("prepare: %v\n%s", err, out.String())
	}
	if !bytes.Contains(out.Bytes(), []byte(`"ready":true`)) || !bytes.Contains(out.Bytes(), []byte("wumode start WI-90")) {
		t.Fatalf("unexpected prepare result: %s", out.String())
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "start", key}, dir, native, nil, &out); err != nil {
		t.Fatalf("start after prepare: %v\n%s", err, out.String())
	}
	if state != "in_progress" || execution == uuid.Nil || strings.Join(writes, ",") != "prepare,claim,start" {
		t.Fatalf("unexpected lifecycle: state=%s exec=%s writes=%v", state, execution, writes)
	}
}
