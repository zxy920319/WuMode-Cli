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
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Exercise the actual command dispatcher and encrypted device slot. Run
// exactly the returned commands, without reconstructing any write payload.
func TestWorkExecutionCommands(t *testing.T) {
	f := workFlow{base: handoffFixture(t)}
	var mu sync.Mutex
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("WuMode-Version", remote.Version)
		var q remote.Request
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			w.WriteHeader(400)
			return
		}
		v, e := f.call(strings.TrimPrefix(r.URL.Path, remote.Prefix), q)
		if e != nil {
			w.WriteHeader(409)
			return
		}
		json.NewEncoder(w).Encode(v)
	}))
	defer server.Close()
	dir, native := t.TempDir(), uuid.NewString()
	project := fixtureHub(t).project
	p := profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	if err := save(devicePath(dir), p); err != nil {
		t.Fatal(err)
	}
	prefix := "wumode --project " + project.String()
	n := 0
	invoke := func(cmd string, dst any) {
		t.Helper()
		if !strings.HasPrefix(cmd, prefix+" ") {
			t.Fatal("route lost", cmd)
		}
		var out bytes.Buffer
		err := run(strings.Fields(cmd)[1:], dir, native, nil, &out)
		if err != nil || json.Unmarshal(out.Bytes(), dst) != nil {
			t.Fatal(cmd, err, out.String())
		}
		n += utf8.RuneCount(out.Bytes())
	}
	var report struct {
		Stopped []struct {
			Schedule string `json:"schedule_if_authorized"`
		}
		Start               map[string]string `json:"after_review_if_allowed"`
		Next, State, Action string
	}
	invoke(prefix+" brief 17 26", &report)
	invoke(prefix+" work 17 26", &report)
	if len(report.Stopped) != 2 {
		t.Fatal(report)
	}
	invoke(report.Stopped[0].Schedule, &report)
	if report.State != "todo" {
		t.Fatal(report)
	}
	invoke(report.Next, &report)
	invoke(report.Start["OLD-017"], &report)
	mu.Lock()
	defer mu.Unlock()
	if report.Action != "started" || report.State != "in_progress" || strings.Join(f.writes, ",") != "manage,claim,start" {
		t.Fatal(report, f.writes)
	}
	t.Logf("brief + work + schedule + work + start: %d characters", n)
	if n > 3400 {
		t.Fatal("command output budget exceeded")
	}
}
