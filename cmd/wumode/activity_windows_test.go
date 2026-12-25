package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestActivityReceiptReplay(t *testing.T) {
	dir := t.TempDir()
	var first []byte
	var sends int
	session, device := uuid.New(), uuid.New()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req remote.Request
		var e observation
		if r.URL.Path != remote.Prefix+"manage" || json.Unmarshal(b, &req) != nil || req.Kind != "activity_observe" || json.Unmarshal(req.Task, &e) != nil || req.Key != e.ID || bytes.Contains(b, []byte("private-text")) {
			t.Error("unexpected request")
			w.WriteHeader(400)
			return
		}
		sends++
		setVersionHeader(w.Header(), remote.Version)
		if sends == 1 {
			first = b
			return
		} // accepted, receipt lost
		if !bytes.Equal(b, first) {
			t.Error("changed on replay")
		}
		id := e.ID
		if sends == 2 {
			id = uuid.New()
		} // stale receipt
		json.NewEncoder(w).Encode(remote.Response{Session: session, Device: device, Context: json.RawMessage(fmt.Sprintf(`{"accepted":true,"event_id":%q}`, id))})
	}))
	defer server.Close()
	p := profile{Origin: server.URL, Project: uuid.New(), Native: uuid.NewString(), Token: uuid.NewString(), Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	j, err := p.queueObservation(dir, observation{Kind: "session_start"})
	if err != nil {
		t.Fatal(err)
	}
	if p.deliverObservation(dir, j.Pending[0], time.Second) == nil {
		t.Fatal("lost receipt")
	}
	other := p
	other.Token = uuid.NewString()
	if q, err := other.activityState(dir, nil); err != nil || len(q.Pending) != 0 {
		t.Fatal("cross-grant queue")
	}
	sync := func() error { return activityCommand(p, dir, []string{"sync"}, strings.NewReader(""), io.Discard) }
	if sync() == nil {
		t.Fatal("mismatched receipt")
	}
	if err = sync(); err != nil {
		t.Fatal(err)
	}
	if err = sync(); err != nil || sends != 3 {
		t.Fatal("replayed confirmed event")
	}
	next, err := p.queueObservation(dir, observation{Kind: "session_start"})
	if err != nil || next.Generation <= j.Generation || len(next.Pending) != 1 || next.LastReceipt.IsZero() {
		t.Fatal("generation or receipt lost")
	}
}

func TestCodexActivitySignals(t *testing.T) {
	sid := uuid.NewString()
	for event, kind := range map[string]string{"SessionStart": "session_start", "UserPromptSubmit": "heartbeat", "PreModelRequest": "turn_start", "PreToolUse": "tool_start", "PostToolUse": "tool_end", "PermissionRequest": "wait_approval", "SubagentStart": "child_start", "SubagentStop": "child_end", "Stop": "stop", "Interrupt": "interrupt", "SessionEnd": "session_end"} {
		var h codexActivity
		if json.Unmarshal([]byte(fmt.Sprintf(`{"session_id":%q,"hook_event_name":%q,"agent_id":"private-text","tool_use_id":"private-text","turn_id":"private-text","prompt":"private-text","tool_input":{"path":"private-text"}}`, sid, event)), &h) != nil {
			t.Fatal(event)
		}
		e, err := h.observation()
		wire, _ := json.Marshal(e)
		if err != nil || e.Kind != kind || e.Turn == "" || strings.HasPrefix(kind, "child_") != (e.Child != "") || bytes.Contains(wire, []byte("private-text")) || bytes.Contains(wire, []byte(sid)) {
			t.Fatal(event)
		}
	}
	if _, err := (codexActivity{Event: "SubagentStop"}).observation(); err == nil {
		t.Fatal("missing child")
	}
	if _, err := (codexActivity{Event: "unexpected"}).observation(); err == nil {
		t.Fatal("unknown event")
	}
}
