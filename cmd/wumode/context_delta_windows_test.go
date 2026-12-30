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
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Each command reads a real protected Windows profile. WUMODE_TEST_CLIENT_EXE
// also exercises persistence between processes without using the installed CLI.
func TestContextDeltaWindows(t *testing.T) {
	h := fixtureHub(t)
	native, other := uuid.NewString(), uuid.NewString()
	readers := map[string]packCall{native: handoffFixture(t), other: handoffFixture(t)}
	root := t.TempDir()
	t.Chdir(t.TempDir())
	next := uuid.New()
	const changed = "Count eligible output only."
	var edited, drift, revoked, wider, transferred atomic.Bool
	var checks atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		var q remote.Request
		action := strings.TrimPrefix(r.URL.Path, remote.Prefix)
		if json.NewDecoder(r.Body).Decode(&q) != nil || readers[q.Native] == nil || q.Project != h.project || q.Key != uuid.Nil || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("identity mismatch or attempted write")
			w.WriteHeader(403)
			return
		}
		if revoked.Load() {
			w.WriteHeader(403)
			return
		}
		// Translate the updated snapshot to the fixture's original identity only
		// after verifying that the CLI requested the new version.
		update := edited.Load()
		if update && action == "context-facts" {
			if q.Snapshot != next || q.Version != h.reply.Version+1 {
				t.Error("facts not bound to current snapshot")
				w.WriteHeader(409)
				return
			}
			q.Snapshot, q.Version = *h.reply.Snapshot, h.reply.Version
		}
		res, err := readers[q.Native](action, q)
		if err != nil {
			t.Error(err)
			w.WriteHeader(503)
			return
		}
		if transferred.Load() && action == "context" {
			res.Assigned = !res.Assigned
		}
		if update {
			replace := func(body []byte) []byte {
				return bytes.ReplaceAll(body, []byte(h.reply.Snapshot.String()), []byte(next.String()))
			}
			switch action {
			case "context":
				var view packView
				if json.Unmarshal(res.Context, &view) != nil || len(view.Ticket.Definition.Acceptance) == 0 {
					t.Error("bad fixture")
					w.WriteHeader(500)
					return
				}
				view.Ticket.Version++
				view.Ticket.Definition.Acceptance[0].Text = changed
				if wider.Load() {
					view.Ticket.Definition.Goal = "Count eligible outputs for the calendar year."
				}
				res.Context = wireJSON(view)
				res.Snapshot = &next
				res.Version++
			case "context-facts":
				var facts pack.Facts
				if err := json.Unmarshal(replace(res.Context), &facts); err != nil {
					t.Error(err)
					w.WriteHeader(500)
					return
				}
				facts.RowVersion++
				facts.Revision = strings.Repeat("b", 64)
				if drift.Load() && checks.Add(1)%2 == 0 {
					facts.Revision = strings.Repeat("c", 64)
				}
				res.Context = wireJSON(facts)
			case "evidence":
				res.Evidence = replace(res.Evidence)
			}
		}
		json.NewEncoder(w).Encode(res)
	}))
	defer server.Close()
	slot := filepath.Join(root, "WuMode", "projects", h.project.String())
	for id := range readers {
		p := profile{Origin: server.URL, Project: h.project, Native: id, Token: "synthetic", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
		if err := save(profilePath(slot, id), p); err != nil {
			t.Fatal(err)
		}
	}

	type reply struct {
		Mode, Code string
		Payload    json.RawMessage
		Content    string    `json:"content_id"`
		Baseline   uuid.UUID `json:"baseline_id"`
		Forgotten  bool
		Metering   pack.Metering
	}
	issue := func(id, command string, input map[string]any, want int) reply {
		t.Helper()
		args := append([]string{"--project", h.project.String()}, strings.Fields(command)...)
		var out, diagnostics bytes.Buffer
		src := bytes.NewReader(wireJSON(input))
		code := 0
		if exe := productEnv("TEST_CLIENT_EXE"); exe != "" {
			cmd := exec.Command(exe, args...)
			cmd.Env = append(os.Environ(), "APPDATA="+root, "LOCALAPPDATA="+root, "CODEX_THREAD_ID="+id)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = src, &out, &diagnostics
			if err := cmd.Run(); err != nil {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				code = exit.ExitCode()
			}
		} else if err := run(args, root, id, src, &out); err != nil {
			var exit packExit
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
			code = int(exit)
		}
		var got reply
		problem := map[int]string{3: "access_denied", 4: "source_changed", 5: "budget_required", 8: "baseline_required"}
		if json.Unmarshal(out.Bytes(), &got) != nil || code != want || got.Code != problem[want] {
			t.Fatalf("%s exit %d (%q), want %d (%q)", command, code, got.Code, want, problem[want])
		}
		if strings.Contains(out.String(), id) || strings.Contains(out.String(), "canary") || strings.Contains(diagnostics.String(), "OLD-17") || want != 0 && (len(got.Payload) != 0 || strings.Contains(out.String(), "Count ")) {
			t.Fatal("private or incomplete context exposed")
		}
		if testing.Verbose() && got.Mode == "delta" && edited.Load() && !wider.Load() {
			t.Logf("SYNTHETIC_AC_DELTA %s", bytes.TrimSpace(out.Bytes()))
		}
		return got
	}

	const compile = "compile-context"
	const saveBaseline = "context-baseline save"
	full := map[string]any{"ticket_key": "OLD-17", "mode": "full", "memory": "off"}
	viewed := issue(native, compile, full, 0)
	if viewed.Mode != "full" || viewed.Content == "" {
		t.Fatal("missing full content ID")
	}
	dir := filepath.Join(root, baselineDirectory)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("full read created baseline storage")
	}
	full["viewed_content_id"] = viewed.Content
	// A blocked store must not be overwritten or trigger a plaintext fallback.
	if err := os.WriteFile(dir, []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	if failed := issue(native, saveBaseline, full, 8); failed.Baseline != uuid.Nil {
		t.Fatal("returned a baseline for unavailable storage")
	}
	if got, err := os.ReadFile(dir); err != nil || string(got) != "occupied" {
		t.Fatal("overwrote a blocked store")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	base := issue(native, saveBaseline, full, 0).Baseline
	if base == uuid.Nil {
		t.Fatal("missing baseline ID")
	}
	file := filepath.Join(dir, baselineName(base.String()))
	saved, err := os.ReadFile(file)
	if err != nil || len(saved) == 0 || bytes.Contains(saved, []byte("OLD-17")) || bytes.Contains(saved, []byte(viewed.Content)) {
		t.Fatal("missing or unprotected baseline")
	}
	delta := map[string]any{"ticket_key": "OLD-17", "mode": "delta", "memory": "off", "baseline_id": base}
	issue(native, compile, delta, 8)
	delta["context_present"] = true
	delete(delta, "baseline_id")
	issue(native, compile, delta, 8)
	delta["baseline_id"] = uuid.New()
	issue(native, compile, delta, 8)
	delta["baseline_id"] = base
	issue(other, compile, delta, 8)
	transferred.Store(true)
	issue(native, compile, delta, 8)
	transferred.Store(false)
	delta["topics"] = []string{"another topic"}
	issue(native, compile, delta, 8)
	delete(delta, "topics")
	same := issue(native, compile, delta, 0)
	if same.Mode != "delta" || !bytes.Contains(same.Payload, []byte("无变化")) {
		t.Fatal("unchanged baseline reported changes")
	}

	edited.Store(true)
	issue(native, saveBaseline, full, 4)
	full["budget_units"] = 512
	issue(native, saveBaseline, full, 5)
	drift.Store(true)
	issue(native, compile, delta, 4)
	drift.Store(false)
	if checks.Load() < 2 {
		t.Fatal("drift test never rechecked facts")
	}
	revoked.Store(true)
	issue(native, compile, delta, 3)
	revoked.Store(false)
	// A single short change can fit under the minimum accepted budget.
	wider.Store(true)
	delta["format"] = "json"
	units := issue(native, compile, delta, 0).Metering.Units
	if units <= 512 {
		t.Fatal("fixture too small to exercise a one-unit budget shortfall")
	}
	delta["budget_units"] = units - 1
	issue(native, compile, delta, 5)
	delta["budget_units"] = units
	issue(native, compile, delta, 0)
	wider.Store(false)
	delete(delta, "format")
	delta["budget_units"] = 512
	for range 2 {
		diff := issue(native, compile, delta, 0)
		text := string(diff.Payload)
		if diff.Mode != "delta" || !strings.Contains(text, "AC-1") || !strings.Contains(text, "改变") || strings.Contains(text, "AC-2") || strings.Contains(text, changed) || strings.Contains(text, "Count every output once.") {
			t.Fatal("lost the changed criterion or advanced the baseline implicitly")
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("failed command or repeated delta published another baseline")
	}
	if after, err := os.ReadFile(file); err != nil || !bytes.Equal(saved, after) {
		t.Fatal("baseline advanced without explicit save")
	}
	revoked.Store(true)
	if !issue(native, "context-baseline forget", map[string]any{"baseline_id": base}, 0).Forgotten {
		t.Fatal("missing forget receipt")
	}
	revoked.Store(false)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("forgotten baseline still on disk")
	}
	issue(native, compile, delta, 8)
}
