package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestOfflineNoteQueuesAndSyncKeepsRequestID(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project := uuid.New()
	hub := &fakeTicket{id: uuid.New(), key: "WI-7", state: "todo", version: 1, snapshot: uuid.New(), session: uuid.New()}
	var mu sync.Mutex
	var reportKeys []uuid.UUID
	offline := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		down := offline
		mu.Unlock()
		if down {
			hj, ok := w.(http.Hijacker)
			if !ok {
				w.WriteHeader(503)
				return
			}
			conn, _, err := hj.Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		w.Header().Set("Witchup-Version", remote.Version)
		var in remote.Request
		_ = json.NewDecoder(r.Body).Decode(&in)
		hub.mu.Lock()
		defer hub.mu.Unlock()
		switch r.URL.Path[len("/remote/v1/"):] {
		case "context":
			_ = json.NewEncoder(w).Encode(hub.context())
		case "claim":
			hub.assigned, hub.version = true, hub.version+1
			_ = json.NewEncoder(w).Encode(hub.context())
		case "start":
			hub.execution, hub.state, hub.assigned, hub.version = uuid.New(), "in_progress", true, hub.version+1
			_ = json.NewEncoder(w).Encode(hub.context())
		case "report":
			reportKeys = append(reportKeys, in.Key)
			_ = json.NewEncoder(w).Encode(hub.context())
		case "complete":
			hub.state = "done"
			_ = json.NewEncoder(w).Encode(hub.context())
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	if err := save(devicePath(dir), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"--project", project.String(), "start", "WI-7"}, dir, native, nil, &out); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	offline = true
	mu.Unlock()
	out.Reset()
	if err := run([]string{"--project", project.String(), "start", "WI-7"}, dir, native, nil, &out); err == nil {
		t.Fatal("offline start succeeded")
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "note", "WI-7", "queued progress"}, dir, native, nil, &out); err != nil || !bytes.Contains(out.Bytes(), []byte("queued")) {
		t.Fatalf("note: %s %v", out.Bytes(), err)
	}
	queued := loadQueue(dir)
	if len(queued) != 1 || queued[0].Status != queuePending || queued[0].Payload.Summary != "queued progress" {
		t.Fatalf("%+v", queued)
	}
	original := queued[0].RequestID
	out.Reset()
	if err := run([]string{"--project", project.String(), "done", "WI-7", "--evidence", "AC-1=later"}, dir, native, nil, &out); err != nil || !bytes.Contains(out.Bytes(), []byte("queued")) {
		t.Fatalf("done: %s %v", out.Bytes(), err)
	}
	mu.Lock()
	offline = false
	mu.Unlock()
	out.Reset()
	if err := run([]string{"--project", project.String(), "sync"}, dir, native, nil, &out); err == nil || !bytes.Contains(out.Bytes(), []byte("complete requires sync --confirm")) {
		t.Fatalf("sync without confirm: %s %v", out.Bytes(), err)
	}
	if hub.state == "done" {
		t.Fatal("complete synced without confirm")
	}
	if len(reportKeys) != 1 || reportKeys[0] != original {
		t.Fatalf("report keys=%v want %s", reportKeys, original)
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "sync", "--confirm"}, dir, native, nil, &out); err != nil {
		t.Fatal(err, out.String())
	}
	if hub.state != "done" {
		t.Fatal("confirmed sync did not complete")
	}
}

func TestSyncConflictKeepsLocalRecord(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project := uuid.New()
	hub := &fakeTicket{id: uuid.New(), key: "WI-7", state: "in_progress", version: 3, snapshot: uuid.New(), session: uuid.New(), assigned: true, execution: uuid.New()}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Witchup-Version", remote.Version)
		var in remote.Request
		_ = json.NewDecoder(r.Body).Decode(&in)
		hub.mu.Lock()
		defer hub.mu.Unlock()
		if r.URL.Path[len("/remote/v1/"):] == "context" {
			_ = json.NewEncoder(w).Encode(hub.context())
			return
		}
		w.WriteHeader(409)
	}))
	defer server.Close()
	if err := save(devicePath(dir), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	rememberExecution(dir, native, profile{Project: project}, hub.context())
	item := queueItem{
		ID: uuid.New(), Action: "report", Status: queuePending, RequestID: uuid.New(),
		Payload: remote.Request{Ticket: hub.id, Snapshot: hub.snapshot, Execution: hub.execution, Version: 3, Summary: "keep me"},
		Native:  native, Project: project, Ticket: hub.id, TicketKey: "WI-7",
		Execution: hub.execution, Snapshot: hub.snapshot, Version: 3, Stamp: requirementStamp(offlineView(executionState{Context: hub.context().Context})),
	}
	item.Payload.Key = item.RequestID
	if err := saveQueueItem(dir, item); err != nil {
		t.Fatal(err)
	}
	hub.snapshot = uuid.New()
	var out bytes.Buffer
	if err := run([]string{"--project", project.String(), "sync"}, dir, native, nil, &out); err == nil {
		t.Fatal("conflict sync succeeded")
	}
	got := loadQueue(dir)
	if len(got) != 1 || got[0].Status != queueConflict || got[0].Payload.Summary != "keep me" {
		t.Fatalf("%+v", got)
	}
}
