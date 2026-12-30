package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestDoctorJSON(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	project, second, device := uuid.New(), uuid.New(), uuid.New()
	session := "cursor:" + uuid.NewString()
	var mode atomic.Int32
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in remote.Request
		if r.URL.Path != remote.Prefix+"status" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Native != mappedNative("cursor", strings.TrimPrefix(session, "cursor:")) || r.Header.Get("Authorization") != "Bearer private-"+in.Project.String() {
			t.Error("wrong operation or identity")
			w.WriteHeader(403)
			return
		}
		if mode.Load() == 2 {
			return
		}
		setVersionHeader(w.Header(), remote.Version)
		if mode.Load() == 1 {
			w.WriteHeader(401)
			return
		}
		if mode.Load() == 3 {
			in.Project = uuid.New()
		}
		ctx, _ := json.Marshal(map[string]any{"project_id": in.Project, "project_scopes": map[string]bool{"read": true, "plan:write": false, "sensitive": true}, "access_pending": true, "unified_device": true, "expires_at": time.Now().Add(time.Hour)})
		json.NewEncoder(w).Encode(remote.Response{Session: uuid.New(), Device: device, CodexDevice: true, Context: ctx})
	}))
	defer server.Close()
	makeProfile := func(root string, id uuid.UUID) string {
		path := writeDevicePath(root)
		if save(path, profile{Project: id, Token: "private-" + id.String(), Origin: server.URL, Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}) != nil {
			t.Fatal("profile")
		}
		return path
	}
	path := makeProfile(dir, project)
	before, _ := os.ReadFile(path)
	makeProfile(productJoin(dir, "projects", second.String()), second)
	runCheck := func(marker string, args ...string) doctorResult {
		t.Helper()
		var out bytes.Buffer
		cmd := append([]string{"--session", session}, args...)
		if err := run(append(cmd, "doctor", "--json"), dir, "", nil, &out); err != nil {
			t.Fatal(err)
		}
		var got doctorResult
		if json.Unmarshal(out.Bytes(), &got) != nil || !strings.Contains(out.String(), marker) {
			t.Fatalf("missing %s", marker)
		}
		for _, bad := range []string{"private-", session, dir, server.URL, "sensitive", "plan:write"} {
			if strings.Contains(out.String(), bad) {
				t.Fatal("disclosed private or denied field")
			}
		}
		for _, c := range got.Checks {
			if c.Source == "" || c.Next == "" || c.Observed <= 0 || c.Revision != 1 || c.Operation == "" || c.Reason == "" || c.State == "" {
				t.Fatal("incomplete diagnostic")
			}
		}
		return got
	}
	var scoped bytes.Buffer
	if err := run([]string{"--session", session, "--project", project.String(), "doctor"}, dir, "", nil, &scoped); err != nil {
		t.Fatal(err)
	}
	var report doctorResult
	if json.Unmarshal(scoped.Bytes(), &report) != nil || len(report.Projects) != 1 || report.Projects[0].Project != project || calls.Swap(0) != 1 {
		t.Fatal("unscoped report")
	}
	all := runCheck("no_event_receipt")
	if len(all.Projects) != 2 || calls.Load() != 2 {
		t.Fatal("missing projects")
	}
	for _, p := range all.Projects {
		if p.Current != (p.Project == project) {
			t.Fatal("wrong default")
		}
	}
	selected := []string{"--project", second.String()}
	data := runCheck("cursor:", selected...)
	if len(data.Projects) != 1 || !data.Projects[0].Current || data.Projects[0].Project != second || calls.Load() != 3 {
		t.Fatal("explicit selection failed")
	}
	runCheck("unconfigured", "--project", uuid.NewString())
	if calls.Load() != 3 {
		t.Fatal("fallback request")
	}
	for i, reason := range []string{"unauthorized", "unsupported", "target_mismatch"} {
		mode.Store(int32(i + 1))
		if len(runCheck(reason, selected...).Projects) != 0 {
			t.Fatal("inactive disclosure")
		}
	}
	server.Close()
	runCheck("offline", selected...)
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("default changed")
	}
	if _, err := os.Stat(slugMapPath(dir)); !os.IsNotExist(err) {
		t.Fatal("wrote slug cache")
	}
}
