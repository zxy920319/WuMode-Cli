package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Exercise DPAPI profile selection and the actual HTTPS command. The only
// endpoint in this fixture is manage. A client cannot perform owner approval.
func TestBusinessCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	dir, native := t.TempDir(), uuid.NewString()
	project, device, session, key := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	input := `{"Kind":"approved","Version":8,"ID":"` + uuid.NewString() + `"}`
	original := `{"request_id":"` + key.String() + `","input":` + input + `}`
	cases := []struct {
		operation, body, state string
		code                   int
		want                   string
	}{
		{"workspace.records", "{}", "", 200, `"context":[]`},
		{"workspace.record", original, "pending", 200, "incompatible Hub"},
		{"workspace.record", original, "", 0, key.String()},
		{"workspace.record", original, "", 200, `"ok":true`},
		{"workspace.record", original, "", 409, "current version"},
		{"workspace.record", original, "", 403, "Do not switch"},
		{"workspace.records", "{}", "", 401, "stop"},
	}
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index := int(calls.Add(1)) - 1
		if index >= len(cases) || r.Method != "POST" || r.URL.Path != remote.Prefix+"manage" || r.Header.Get("Authorization") != "Bearer test-business" {
			t.Error("unexpected request or attempted owner call")
			w.WriteHeader(404)
			return
		}
		c := cases[index]
		var req remote.Request
		var task struct {
			Operation string
			Input     json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Kind != "business" || req.Project != project || req.Native != native || json.Unmarshal(req.Task, &task) != nil || task.Operation != c.operation {
			t.Error("wrong operation or session")
		}
		if c.body == "{}" {
			if req.Key != uuid.Nil || string(task.Input) != "{}" {
				t.Error("wrong read envelope")
			}
		} else if req.Key != key || string(task.Input) != input {
			t.Error("client changed key or input")
		}
		w.Header().Set("WuMode-Version", remote.Version)
		if c.code == 0 {
			panic(http.ErrAbortHandler)
		}
		if c.code != 200 {
			http.Error(w, "private details", c.code)
			return
		}
		raw := json.RawMessage(`{"ok":true}`)
		if c.body == "{}" {
			raw = json.RawMessage("[]")
		}
		if c.state != "" && c.code == 200 {
			raw = json.RawMessage(`{"state":"pending","owner_path":"obsolete"}`)
		}
		json.NewEncoder(w).Encode(remote.Response{Session: session, Device: device, Context: raw, LocalPath: "private details"})
	}))
	defer srv.Close()
	p := profile{Origin: srv.URL, Project: project, Token: "test-business", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})}
	slot := filepath.Join(deviceDir(dir, device), "WuMode", "projects", project.String())
	if err := save(devicePath(slot), p); err != nil {
		t.Fatal(err)
	}
	for index, c := range cases {
		args := []string{"--device", device.String(), "--project", project.String(), "business", c.operation}
		var stdout, stderr bytes.Buffer
		var err error
		stdin := strings.NewReader(c.body)
		if exe := productEnv("TEST_CLIENT_EXE"); exe != "" {
			if !filepath.IsAbs(exe) {
				t.Fatal("expected absolute executable path")
			}
			cmd := exec.Command(exe, args...)
			cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "CODEX_THREAD_ID="+native)
			cmd.Stdout, cmd.Stderr, cmd.Stdin = &stdout, &stderr, stdin
			err = cmd.Run()
		} else {
			err = run(args, dir, native, stdin, &stdout)
			if err != nil {
				stderr.WriteString(err.Error())
			}
		}
		output := stdout.String() + stderr.String()
		if int(calls.Load()) != index+1 || (c.code == 200 && c.state == "") != (err == nil) || !strings.Contains(output, c.want) || strings.Contains(output, "test-business") || strings.Contains(output, "private details") {
			t.Fatalf("step %d: unexpected status, call count or output: %v %s", index, err, output)
		}
		if (c.code != 200 || c.state != "") && stdout.Len() != 0 {
			t.Fatal("returned content after failure")
		}
	}
}
