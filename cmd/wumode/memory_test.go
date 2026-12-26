package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestMemorySession(t *testing.T) {
	device := uuid.New()
	project := uuid.New()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		if r.Header.Get("Origin") != "https://"+r.Host {
			t.Error("origin")
		}
		switch r.URL.Path {
		case remote.Prefix + "manage":
			var in remote.Request
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Kind != "memory_read" || in.Project != project || in.Native == "" || r.Header.Get("Authorization") != "Bearer test-hub" {
				t.Error("wrong route")
			}
			json.NewEncoder(w).Encode(map[string]any{"device_id": device, "session_id": uuid.New(), "context": map[string]string{"Mode": "off"}})
			return
		case remote.Prefix + "status":
			var in remote.Request
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Native == "" || r.Header.Get("Authorization") != "Bearer test-hub" {
				t.Error("status")
			}
			json.NewEncoder(w).Encode(map[string]any{"device_id": device, "session_id": uuid.New(), "context": map[string]any{"project_id": in.Project, "memory_read": true, "unified_device": true}})
			return
		case remote.Prefix + "memory-check":
			var in struct{ Device, Project uuid.UUID }
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Device != device || in.Project == uuid.Nil {
				t.Error("check")
			}
			json.NewEncoder(w).Encode(map[string]string{"scope": "memory:read"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-memory" {
			t.Error("missing access")
		}
		if r.Method == "POST" {
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["project_id"] != project.String() {
				t.Error("project")
			}
		}
		switch r.URL.Query().Get("snapshot") {
		case "old":
			w.WriteHeader(409)
		case "lag":
			w.Header().Set("WuMode-Memory-State", "index_lag")
			w.WriteHeader(503)
		case "down":
			w.WriteHeader(503)
		case "deny":
			w.WriteHeader(401)
		default:
			json.NewEncoder(w).Encode(map[string]string{"path": r.URL.Path})
			return
		}
		w.Write([]byte("test-memory"))
	}))
	defer server.Close()
	hub := profile{Origin: server.URL, Project: project, Native: uuid.NewString(), Token: "test-hub", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	p := hub
	p.Native = device.String()
	p.Token = "test-memory"
	for cmd, body := range map[string]string{"work": `{"Action":"capabilities"}`, "status": "", "graph": "{}", "spaces": "", "search": `{"query":"示例"}`, "context": `{"task":"test","token_budget":99}`, "document": `{"document_id":"reference:one/two","snapshot":"v"}`, "chunk": `{"chunk_id":"x","snapshot":"v"}`} {
		var out bytes.Buffer
		if err := hub.memory(p, device, cmd, strings.NewReader(body), &out); err != nil || !json.Valid(out.Bytes()) || strings.Contains(out.String(), "test-") {
			t.Fatal(cmd, err)
		}
	}
	for snap, msg := range map[string]string{"old": "409", "down": "service unavailable", "lag": "index is catching up", "deny": "consent"} {
		var out bytes.Buffer
		err := hub.memory(p, device, "chunk", strings.NewReader(`{"chunk_id":"x","snapshot":"`+snap+`"}`), &out)
		if err == nil || !strings.Contains(err.Error(), msg) || strings.Contains(err.Error(), p.Token) || out.Len() != 0 {
			t.Fatal(snap)
		}
	}
	if runtime.GOOS == "windows" {
		dir := t.TempDir()
		for _, id := range []uuid.UUID{project, uuid.New()} {
			hub.Project = id
			hub.Native = ""
			p.Project = id
			root := filepath.Join(dir, "WuMode")
			if save(devicePath(filepath.Join(root, "projects", id.String())), hub) != nil || save(filepath.Join(root, "products", "memory", id.String()+".dpapi"), p) != nil {
				t.Fatal("save")
			}
			var out bytes.Buffer
			if err := run([]string{"--project", id.String(), "memory", "spaces"}, dir, uuid.NewString(), strings.NewReader(""), &out); err != nil || !strings.Contains(out.String(), id.String()) {
				t.Fatal(err)
			}
		}
	}
}
func TestProjectlessOwnerMemory(t *testing.T) {
	closed := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Origin") != "https://"+r.Host {
			t.Error("headers")
		}
		if r.URL.Path == "/owner/sessions" {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "temporary", Secure: true, Path: "/"})
			w.Write([]byte(`{"csrf":"csrf-only","current":"sid"}`))
			return
		}
		if _, err := r.Cookie("session"); err != nil || r.Header.Get("X-CSRF-Token") != "csrf-only" {
			t.Error("session")
		}
		if r.URL.Path == "/owner/revoke" {
			closed = true
			return
		}
		if r.URL.Path != "/owner/personal-memory" {
			t.Error(r.URL.Path)
		}
		w.Write([]byte(`{"Items":[]}`))
	}))
	defer server.Close()
	p := profile{Origin: server.URL, Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	var out bytes.Buffer
	if err := p.ownerMemory(strings.NewReader(`{"Command":{"Action":"list"}}`), &out); err != nil || !closed || strings.TrimSpace(out.String()) != `{"Items":[]}` {
		t.Fatal(err)
	}
}
