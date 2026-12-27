package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestRequirementProtocol(t *testing.T) {
	project, device, ticket, session := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var version, reads atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in remote.Request
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Project != project {
			t.Error("wrong project")
			return
		}
		setVersionHeader(w.Header(), remote.Version)
		ctx := map[string]any{"project_id": project, "requirement_protocol": version.Load()}
		if r.URL.Path == remote.Prefix+"manage" {
			reads.Add(1)
			if in.Kind != "requirement_view" || in.Object != ticket || in.Key != uuid.Nil {
				t.Error("unexpected write")
			}
			ctx = map[string]any{"ticket_id": ticket, "schema_version": 1, "review": []string{"partial"}}
		}
		raw, _ := json.Marshal(ctx)
		json.NewEncoder(w).Encode(remote.Response{Session: session, Device: device, Context: raw})
	}))
	defer server.Close()
	dir := t.TempDir()
	if save(writeDevicePath(dir), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}) != nil {
		t.Fatal("setup")
	}
	query := func(want string) {
		var out bytes.Buffer
		if run([]string{"--project", project.String(), "requirements", ticket.String()}, dir, session.String(), nil, &out) != nil || !bytes.Contains(out.Bytes(), []byte(want)) {
			t.Fatal("missing", want)
		}
	}
	query("unknown")
	if reads.Load() != 0 {
		t.Fatal("unsupported operation")
	}
	version.Store(1)
	query("partial")
	if reads.Load() != 1 {
		t.Fatal("unexpected read count")
	}
}
