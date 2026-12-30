package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Exercise the local dispatcher and a disposable protected profile. Supplying
// the optional exe runs the same test across the actual process boundary.
func TestPackWindowsJourney(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	h := fixtureHub(t)
	t.Chdir(t.TempDir())
	var mu sync.Mutex
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var q remote.Request
		if json.NewDecoder(r.Body).Decode(&q) != nil || q.Project != h.project || q.Native != native || q.Key != uuid.Nil {
			t.Error("wrong route or mutation key")
			w.WriteHeader(403)
			return
		}
		v, err := h.call(strings.TrimPrefix(r.URL.Path, remote.Prefix), q)
		if err == coreHTTPError(503) {
			w.Header().Set("WuMode-Version", remote.Version)
			w.WriteHeader(503)
			return
		}
		if err != nil {
			t.Error(err)
			w.WriteHeader(503)
			return
		}
		w.Header().Set("WuMode-Version", remote.Version)
		json.NewEncoder(w).Encode(v)
	}))
	defer server.Close()
	slot := filepath.Join(dir, "WuMode", "projects", h.project.String())
	file := profilePath(slot, native)
	p := profile{Origin: server.URL, Project: h.project, Native: native, Token: "synthetic", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	if err := save(file, p); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(file)
	exercise := func(code int, parts ...string) {
		t.Helper()
		args := []string{"--project", h.project.String(), "compile-context"}
		input := strings.NewReader(`{"ticket_key":"OLD-17"}`)
		var out bytes.Buffer
		if exe := productEnv("TEST_CLIENT_EXE"); exe != "" {
			cmd := exec.Command(exe, args...)
			cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "CODEX_THREAD_ID="+native)
			cmd.Stdin = input
			cmd.Stdout = &out
			err := cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != code {
				t.Fatal("exit", err, out.String())
			}
		} else if err := run(args, dir, native, input, &out); err != packExit(code) {
			t.Fatal(code, err, out.String())
		}
		if !json.Valid(out.Bytes()) || strings.Contains(out.String(), native) {
			t.Fatal("invalid or unfiltered response")
		}
		for _, s := range parts {
			if !strings.Contains(out.String(), s) {
				t.Fatal("missing", s)
			}
		}
		after, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("changed profile")
		}
		if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if !d.IsDir() && path != file {
				t.Error("wrote an extra file")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	exercise(7, "OLD-17", "AC-1", "AC-2", "todo", "无已验证进展", "下一步", "sources")
	server.Close()
	exercise(6, "source_unavailable")
}
