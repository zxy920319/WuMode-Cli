package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type fakeTicket struct {
	parent, unready bool
	mu              sync.Mutex
	id              uuid.UUID
	key             string
	state           string
	version         int64
	snapshot        uuid.UUID
	execution       uuid.UUID
	assigned        bool
	session         uuid.UUID
	continuing      uuid.UUID
	created         int
	writes          []string
	lastKey         uuid.UUID
	definition      map[string]any
}

func (f *fakeTicket) context() remote.Response {
	ticket := f.id
	snap := f.snapshot
	out := remote.Response{
		Session: f.session, Device: f.session, Ticket: &ticket, TicketKey: f.key,
		State: f.state, Version: f.version, Snapshot: &snap, Assigned: f.assigned,
	}
	if f.execution != uuid.Nil {
		id := f.execution
		out.Execution = &id
	}
	if f.continuing != uuid.Nil {
		id := f.continuing
		out.Continuable = &id
	}
	def := f.definition
	if def == nil {
		def = map[string]any{"acceptance": []map[string]any{{"id": "AC-1", "required": true, "text": "works"}}}
	}
	out.Context, _ = json.Marshal(map[string]any{
		"leaf": !f.parent, "ready": !f.unready,
		"ticket": map[string]any{
			"title": "Fixture", "type": "general", "prepared": true, "definition": def,
		},
	})
	return out
}

func TestLifecycleStartNoteDoneAndExactMatch(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	hub := &fakeTicket{id: uuid.New(), key: "WI-7", state: "todo", version: 1, snapshot: uuid.New(), session: uuid.New()}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		var in remote.Request
		_ = json.NewDecoder(r.Body).Decode(&in)
		hub.mu.Lock()
		defer hub.mu.Unlock()
		action := r.URL.Path[len("/remote/v1/"):]
		switch action {
		case "status":
			ctx, _ := json.Marshal(map[string]any{"project_id": in.Project, "unified_device": true})
			_ = json.NewEncoder(w).Encode(remote.Response{Session: hub.session, Device: device, Context: ctx})
		case "context":
			if in.TicketKey != "" && in.TicketKey != hub.key && in.TicketKey != "WI-7" {
				w.WriteHeader(404)
				return
			}
			_ = json.NewEncoder(w).Encode(hub.context())
		case "claim":
			hub.writes = append(hub.writes, "claim")
			hub.lastKey = in.Key
			hub.assigned, hub.state, hub.version = true, "todo", hub.version+1
			_ = json.NewEncoder(w).Encode(hub.context())
		case "start":
			hub.writes = append(hub.writes, "start:"+in.Kind)
			hub.execution, hub.state, hub.version, hub.assigned = uuid.New(), "in_progress", hub.version+1, true
			_ = json.NewEncoder(w).Encode(hub.context())
		case "report":
			hub.writes = append(hub.writes, "report:"+in.Summary)
			_ = json.NewEncoder(w).Encode(hub.context())
		case "complete":
			hub.writes = append(hub.writes, "complete")
			hub.state, hub.version = "done", hub.version+1
			_ = json.NewEncoder(w).Encode(hub.context())
		case "manage":
			hub.created++
			hub.key = "WI-8"
			hub.id = in.Object
			out := hub.context()
			out.TicketKey = hub.key
			_ = json.NewEncoder(w).Encode(out)
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	slot := filepath.Join(dir, "WuMode", "projects", project.String())
	if err := save(devicePath(dir), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	_ = slot
	var out bytes.Buffer
	if err := run([]string{"--project", project.String(), "start", "login screen"}, dir, native, nil, &out); err == nil {
		t.Fatal("title start succeeded")
	}
	for _, parent := range []bool{false, true} {
		hub.parent = parent
		hub.unready = !parent
		if err := run([]string{"--project", project.String(), "start", "WI-7"}, dir, native, nil, &out); err == nil || len(hub.writes) != 0 {
			t.Fatal("unready or group was claimed", hub.writes)
		}
	}
	hub.parent = false
	hub.unready = false
	if hub.created != 0 {
		t.Fatal("start created a ticket from a title")
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "start", "WI-7"}, dir, native, nil, &out); err != nil {
		t.Fatal(err)
	}
	if hub.state != "in_progress" || hub.execution == uuid.Nil {
		t.Fatalf("start state=%s exec=%s writes=%v", hub.state, hub.execution, hub.writes)
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "start", "WI-7"}, dir, native, nil, &out); err != nil || !bytes.Contains(out.Bytes(), []byte("resumed")) {
		t.Fatalf("resume: %s %v", out.Bytes(), err)
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "note", "WI-7", "still working"}, dir, native, nil, &out); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "done", "WI-7", "--check"}, dir, native, nil, &out); err != nil || !bytes.Contains(out.Bytes(), []byte("AC-1")) {
		t.Fatalf("check: %s %v", out.Bytes(), err)
	}
	if hub.state != "in_progress" {
		t.Fatal("done --check completed the ticket")
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "done", "WI-7"}, dir, native, nil, &out); err == nil {
		t.Fatal("done invented evidence")
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "done", "WI-7", "--evidence", "AC-1=observed"}, dir, native, nil, &out); err != nil {
		t.Fatal(err)
	}
	if hub.state != "done" {
		t.Fatal("done did not complete")
	}
}

func TestLifecycleTakeShowsPreviewUntilConfirm(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	prev := uuid.New()
	hub := &fakeTicket{id: uuid.New(), key: "WI-3", state: "in_progress", version: 4, snapshot: uuid.New(), session: uuid.New(), continuing: prev}
	var starts int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		var in remote.Request
		_ = json.NewDecoder(r.Body).Decode(&in)
		hub.mu.Lock()
		defer hub.mu.Unlock()
		switch r.URL.Path[len("/remote/v1/"):] {
		case "context":
			_ = json.NewEncoder(w).Encode(hub.context())
		case "start":
			starts++
			if in.Kind != "continue_active" || in.Execution != prev {
				w.WriteHeader(400)
				return
			}
			hub.continuing, hub.assigned, hub.execution, hub.version = uuid.Nil, true, uuid.New(), hub.version+1
			_ = json.NewEncoder(w).Encode(hub.context())
		default:
			ctx, _ := json.Marshal(map[string]any{"project_id": in.Project, "unified_device": true})
			_ = json.NewEncoder(w).Encode(remote.Response{Session: hub.session, Device: device, Context: ctx})
		}
	}))
	defer server.Close()
	if err := save(devicePath(dir), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := run([]string{"--project", project.String(), "take", "WI-3"}, dir, native, nil, &out)
	if err == nil || starts != 0 || !bytes.Contains(out.Bytes(), []byte(prev.String())) {
		t.Fatalf("preview: %s %v starts=%d", out.Bytes(), err, starts)
	}
	out.Reset()
	if err := run([]string{"--project", project.String(), "take", "WI-3", "--from", prev.String(), "--confirm"}, dir, native, nil, &out); err != nil {
		t.Fatal(err)
	}
	if starts != 1 || !hub.assigned {
		t.Fatalf("take writes=%d assigned=%v", starts, hub.assigned)
	}
}

func TestLifecycleOccupiedTicketDoesNotClaimOrPair(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project := uuid.New()
	ticket := fakeTicket{id: uuid.New(), key: "WI-3", state: "blocked", version: 4, snapshot: uuid.New(), session: uuid.New()}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		if r.URL.Path != remote.Prefix+"context" {
			t.Error("unexpected write or pairing")
		}
		json.NewEncoder(w).Encode(ticket.context())
	}))
	defer server.Close()
	if err := save(devicePath(dir), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"start", "take"} {
		var out bytes.Buffer
		err := run([]string{"--project", project.String(), action, "WI-3"}, dir, native, nil, &out)
		if err == nil || !strings.Contains(err.Error(), "assigned elsewhere") {
			t.Fatal("missing ownership reason", err)
		}
	}
}

func TestLifecycleStartNewCreatesOnlyWhenAsked(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project := uuid.New()
	hub := &fakeTicket{id: uuid.New(), key: "WI-8", state: "todo", version: 1, snapshot: uuid.New(), session: uuid.New()}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		var in remote.Request
		_ = json.NewDecoder(r.Body).Decode(&in)
		hub.mu.Lock()
		defer hub.mu.Unlock()
		switch r.URL.Path[len("/remote/v1/"):] {
		case "manage":
			hub.created++
			out := hub.context()
			_ = json.NewEncoder(w).Encode(out)
		case "context":
			_ = json.NewEncoder(w).Encode(hub.context())
		case "claim":
			hub.assigned, hub.version = true, hub.version+1
			_ = json.NewEncoder(w).Encode(hub.context())
		case "start":
			hub.execution, hub.state, hub.assigned, hub.version = uuid.New(), "in_progress", true, hub.version+1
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
	if err := run([]string{"--project", project.String(), "start", "--new", "Explicit title"}, dir, native, nil, &out); err != nil {
		t.Fatal(err)
	}
	if hub.created != 1 || hub.state != "in_progress" {
		t.Fatalf("created=%d state=%s", hub.created, hub.state)
	}
}

func TestBareLifecycleCommandsUseLifecyclePath(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	hub := &fakeTicket{id: uuid.New(), key: "WI-7", state: "todo", version: 1, snapshot: uuid.New(), session: uuid.New()}
	var starts int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		action := r.URL.Path[len("/remote/v1/"):]
		switch action {
		case "status":
			ctx, _ := json.Marshal(map[string]any{"project_id": project, "unified_device": true})
			_ = json.NewEncoder(w).Encode(remote.Response{Session: hub.session, Device: device, Context: ctx})
		case "start":
			starts++
			w.WriteHeader(400)
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	if err := save(devicePath(dir), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	prefix := []string{"--project", project.String()}
	for _, args := range [][]string{{"take", "nope"}, {"note", "nope", "progress"}, {"done", "nope"}, {"start", "nope"}} {
		err := run(append(append([]string{}, prefix...), args...), dir, native, nil, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "ticket key must match exactly") {
			t.Fatalf("%v used the wrong path: %v", args, err)
		}
	}
	startBody, _ := json.Marshal(map[string]any{"ticket_id": hub.id, "snapshot_id": hub.snapshot, "row_version": 1, "request_id": uuid.New(), "workspace_report": map[string]any{}})
	if err := run(append(append([]string{}, prefix...), "start"), dir, native, bytes.NewReader(startBody), &bytes.Buffer{}); err == nil || strings.Contains(err.Error(), "ticket key") {
		t.Fatalf("bare start used ticket lifecycle: %v", err)
	}
	if starts == 0 {
		t.Fatal("bare start did not reach the Hub JSON remote action")
	}
	for _, name := range []string{"take", "note", "done"} {
		if err := run(append(append([]string{}, prefix...), name), dir, native, nil, &bytes.Buffer{}); err != invalid {
			t.Fatalf("bare %s: %v", name, err)
		}
	}
}
