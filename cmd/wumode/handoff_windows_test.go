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

// Two independent Windows profiles share only a project and a ticket key.
// WUMODE_TEST_CLIENT_EXE crosses a process boundary for each invocation.
func TestHandoffWindows(t *testing.T) {
	sessions := make([]packCall, 6)
	for i := range sessions {
		sessions[i] = handoffFixture(t)
	}
	t.Chdir(t.TempDir())
	project := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	issue := func(native string, input string, want int) string {
		t.Helper()
		root := t.TempDir()
		var mu sync.Mutex
		call := sessions[0]
		sessions = sessions[1:]
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			action := strings.TrimPrefix(r.URL.Path, remote.Prefix)
			var q remote.Request
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.Native != native || q.Project != project || q.Key != uuid.Nil || r.Header.Get("Authorization") != "Bearer synthetic" {
				t.Error("identity or mutation")
				w.WriteHeader(403)
				return
			}
			switch action + "/" + q.Kind {
			case "status/", "manage/capabilities", "context/", "context/publication", "evidence/", "context-facts/":
			default:
				t.Error("unexpected operation", action, q.Kind)
				w.WriteHeader(403)
				return
			}
			res, err := call(action, q)
			if err != nil {
				t.Error(err)
				w.WriteHeader(503)
				return
			}
			w.Header().Set("WuMode-Version", remote.Version)
			json.NewEncoder(w).Encode(res)
		}))
		defer srv.Close()
		dir := filepath.Join(root, "WuMode", "projects", project.String())
		file := profilePath(dir, native)
		if err := save(file, profile{Origin: srv.URL, Project: project, Native: native, Token: "synthetic", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})}); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(file)
		args := []string{"--project", project.String(), "compile-context"}
		var out, diagnostics bytes.Buffer
		code := 0
		if exe := productEnv("TEST_CLIENT_EXE"); exe != "" {
			cmd := exec.Command(exe, args...)
			cmd.Env = append(os.Environ(), "APPDATA="+root, "LOCALAPPDATA="+root, "CODEX_THREAD_ID="+native)
			cmd.Stdin = strings.NewReader(input)
			cmd.Stdout = &out
			cmd.Stderr = &diagnostics
			if err := cmd.Run(); err != nil {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				code = exit.ExitCode()
			}
		} else if err := run(args, root, native, strings.NewReader(input), &out); err != nil {
			var exit packExit
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
			code = int(exit)
		}
		after, _ := os.ReadFile(file)
		if !bytes.Equal(before, after) || !json.Valid(out.Bytes()) || strings.Contains(out.String(), native) || strings.Contains(diagnostics.String(), "OLD-17") || code != want {
			var problem struct{ Code, Error string }
			json.Unmarshal(out.Bytes(), &problem)
			t.Fatalf("expected %d, got %d (%d response bytes) %v", want, code, out.Len(), problem)
		}
		return out.String()
	}
	ptr := issue(uuid.NewString(), `{"ticket_key":"OLD-17","mode":"pointer"}`, 0)
	if previous := os.Getenv("WUMODE_PILOT_OLD_EXE"); previous != "" {
		t.Run("previous client with new capability catalog", func(t *testing.T) {
			t.Setenv("WUMODE_TEST_CLIENT_EXE", previous)
			body := issue(uuid.NewString(), `{"ticket_key":"OLD-17","mode":"preview"}`, 7)
			if !strings.Contains(body, "AC-1") || strings.Contains(body, "facts_revision") {
				t.Fatal("old preview lost scope or claimed a new capability")
			}
		})
	}
	if !strings.Contains(ptr, project.String()) || !strings.Contains(ptr, "OLD-17") || strings.Contains(ptr, "Count the reports") {
		t.Fatal("not a minimal pointer")
	}
	for _, format := range []string{"markdown", "json"} {
		res := issue(uuid.NewString(), `{"ticket_key":"OLD-17","mode":"full","format":"`+format+`","memory":"off"}`, 0)
		for _, s := range []string{"目标", "动机", "已确定事项", "否决方案及理由", "已验证成果", "未完成项", "下一步", "AC-1", "AC-2", "abc", "facts_revision", "citations"} {
			if !strings.Contains(res, s) {
				t.Fatal(format, s)
			}
		}
	}
	for _, bad := range []struct {
		options string
		code    int
	}{{`"budget_units":512`, 5}, {`"memory":"required","topics":["Reports"]`, 3}} {
		res := issue(uuid.NewString(), `{"ticket_key":"OLD-17","mode":"full",`+bad.options+`}`, bad.code)
		if strings.Contains(res, "payload") || strings.Contains(res, "Count the reports") {
			t.Fatal("released incomplete note")
		}
	}
}
