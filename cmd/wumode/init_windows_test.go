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
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func initTestHub(t *testing.T, native string, device uuid.UUID, scopes map[string]bool, state string) *httptest.Server {
	t.Helper()
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("WuMode-Version") != remote.Version {
			w.WriteHeader(http.StatusUpgradeRequired)
			return
		}
		action := strings.TrimPrefix(r.URL.Path, remote.Prefix)
		var in remote.Request
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Native != native || in.Project == uuid.Nil {
			t.Error("invalid request identity")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+in.Project.String() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("WuMode-Version", remote.Version)
		response := remote.Response{Session: uuid.New(), Device: device}
		switch action {
		case "status":
			response.Context, _ = json.Marshal(map[string]any{
				"project_id":       in.Project,
				"managed_by":       device,
				"unified_device":   true,
				"access_pending":   false,
				"project_scopes":   scopes,
				"workspace_scopes": map[string]bool{},
			})
		case "overview":
			response.Context, _ = json.Marshal(map[string]any{
				"Repository":           map[string]any{"name": "example/demo"},
				"instruction_revision": "rev-1",
			})
		case "history":
			response.Context, _ = json.Marshal(map[string]any{"tasks": []any{
				map[string]any{"id": uuid.NewString(), "key": "WI-7", "title": "ship onboarding", "state": "todo", "version": 2, "rank": 10},
				map[string]any{"id": uuid.NewString(), "key": "WI-8", "title": "finished", "state": "done", "version": 3},
			}})
		case "context":
			response.State = state
			response.TicketKey = in.TicketKey
		default:
			t.Errorf("unexpected action %q", action)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(response)
	}))
}

func initTestCert(t *testing.T, server *httptest.Server) []byte {
	t.Helper()
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
}

func initTestGit(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, args := range [][]string{
		{"init"},
		{"remote", "add", "origin", "https://github.com/example/demo.git"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s %v", args, out, err)
		}
	}
	return root
}

func TestInitWritesConfigAndNextUsesIt(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	scopes := map[string]bool{
		"read": true, "plan:write": true, "claim": true,
		"execution:start": true, "execution:report": true, "execution:complete": true,
	}
	server := initTestHub(t, native, device, scopes, "")
	defer server.Close()
	if err := save(devicePath(deviceDir(dir, device)), profile{
		Origin: server.URL, Project: project, Token: project.String(), Roots: initTestCert(t, server),
	}); err != nil {
		t.Fatal(err)
	}
	root := initTestGit(t)
	t.Chdir(root)
	var out bytes.Buffer
	if err := run([]string{"init"}, dir, native, nil, &out); err != nil {
		t.Fatalf("init: %v\n%s", err, out.String())
	}
	var result initResult
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Status != "ready" ||
		result.ProjectID != project.String() || result.HubURL != server.URL || result.Next != "wumode next" {
		t.Fatalf("unexpected init result: %s", out.String())
	}
	config, err := readProjectConfig(projectConfigPath(root))
	if err != nil || config.SchemaVersion != 1 || config.HubURL != server.URL || config.ProjectID != project.String() {
		t.Fatalf("config: %+v %v", config, err)
	}
	raw, _ := os.ReadFile(projectConfigPath(root))
	if bytes.Contains(raw, []byte(project.String())) == false || bytes.Contains(raw, []byte("wu2_")) {
		t.Fatalf("config leaked or lost identity: %s", raw)
	}
	out.Reset()
	if err := run([]string{"init", "--list"}, dir, native, nil, &out); err != nil {
		t.Fatalf("list candidates: %v\n%s", err, out.String())
	}
	var listed initResult
	if json.Unmarshal(out.Bytes(), &listed) != nil || listed.Status != "candidates" ||
		len(listed.Candidates) != 1 || listed.Candidates[0].ProjectID != project.String() ||
		listed.Candidates[0].Repository != "example/demo" {
		t.Fatalf("unexpected candidates: %s", out.String())
	}
	// A second init is a no-op and leaves the existing file in place.
	before, _ := os.Stat(projectConfigPath(root))
	out.Reset()
	if err := run([]string{"init"}, dir, native, nil, &out); err != nil {
		t.Fatalf("second init: %v\n%s", err, out.String())
	}
	after, _ := os.Stat(projectConfigPath(root))
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("idempotent init rewrote config")
	}
	out.Reset()
	if err := run([]string{"next"}, dir, native, nil, &out); err != nil {
		t.Fatalf("next: %v\n%s", err, out.String())
	}
	var next nextResult
	if json.Unmarshal(out.Bytes(), &next) != nil || next.ProjectID != project.String() ||
		next.Total != 1 || len(next.Tickets) != 1 || next.Tickets[0].Key != "WI-7" || next.Next != "" {
		t.Fatalf("unexpected next result: %s", out.String())
	}
}

func TestInitRequiresRelinkAndBlocksActiveExecution(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	before, afterProject, device := uuid.New(), uuid.New(), uuid.New()
	scopes := map[string]bool{
		"read": true, "plan:write": true, "claim": true,
		"execution:start": true, "execution:report": true, "execution:complete": true,
	}
	server := initTestHub(t, native, device, scopes, "in_progress")
	defer server.Close()
	deviceRoot := deviceDir(dir, device)
	if err := save(devicePath(deviceRoot), profile{
		Origin: server.URL, Project: before, Token: before.String(), Roots: initTestCert(t, server),
	}); err != nil {
		t.Fatal(err)
	}
	root := initTestGit(t)
	t.Chdir(root)
	var out bytes.Buffer
	if err := run([]string{"init"}, dir, native, nil, &out); err != nil {
		t.Fatalf("initial init: %v\n%s", err, out.String())
	}
	slot := filepath.Join(deviceRoot, "WuMode", "projects", afterProject.String())
	if err := save(profilePath(slot, native), profile{
		Origin: server.URL, Project: afterProject, Native: native, Token: afterProject.String(), Roots: initTestCert(t, server),
	}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"init", "--project-id", afterProject.String()}, dir, native, nil, &out); err == nil {
		t.Fatal("changed binding without --relink")
	}
	var result initResult
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Status != "binding_exists" ||
		!strings.Contains(result.Next, "--relink") {
		t.Fatalf("missing relink hint: %s", out.String())
	}
	if err := saveExecution(dir, executionState{
		Execution: uuid.New(), Ticket: uuid.New(), TicketKey: "WI-7",
		Project: before, Device: device, Native: native, Checkout: root,
	}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"init", "--project-id", afterProject.String(), "--relink"}, dir, native, nil, &out); err == nil {
		t.Fatal("relinked during active execution")
	}
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Status != "active_execution" {
		t.Fatalf("missing active execution guard: %s", out.String())
	}
	config, err := readProjectConfig(projectConfigPath(root))
	if err != nil || config.ProjectID != before.String() {
		t.Fatalf("blocked relink changed config: %+v %v", config, err)
	}
}

func TestInitMissingScopesDoesNotWriteConfig(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	server := initTestHub(t, native, device, map[string]bool{"read": true}, "")
	defer server.Close()
	if err := save(devicePath(deviceDir(dir, device)), profile{
		Origin: server.URL, Project: project, Token: project.String(), Roots: initTestCert(t, server),
	}); err != nil {
		t.Fatal(err)
	}
	root := initTestGit(t)
	t.Chdir(root)
	var out bytes.Buffer
	if err := run([]string{"init"}, dir, native, nil, &out); err == nil {
		t.Fatal("init succeeded with missing scopes")
	}
	var result initResult
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Status != "missing_scopes" || len(result.MissingScopes) == 0 {
		t.Fatalf("unexpected result: %s", out.String())
	}
	if !strings.Contains(result.Next, "device and agent in Access management") {
		t.Fatal("missing owner review guidance")
	}
	if _, err := os.Stat(projectConfigPath(root)); !os.IsNotExist(err) {
		t.Fatal("config written with incomplete authorization")
	}
}

func TestInitRelinkReplacesConfigWhenNoWorkIsActive(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	before, after, device := uuid.New(), uuid.New(), uuid.New()
	scopes := map[string]bool{
		"read": true, "plan:write": true, "claim": true,
		"execution:start": true, "execution:report": true, "execution:complete": true,
	}
	server := initTestHub(t, native, device, scopes, "done")
	defer server.Close()
	deviceRoot := deviceDir(dir, device)
	if err := save(devicePath(deviceRoot), profile{
		Origin: server.URL, Project: before, Token: before.String(), Roots: initTestCert(t, server),
	}); err != nil {
		t.Fatal(err)
	}
	root := initTestGit(t)
	t.Chdir(root)
	var out bytes.Buffer
	if err := run([]string{"init"}, dir, native, nil, &out); err != nil {
		t.Fatalf("initial init: %v\n%s", err, out.String())
	}
	slot := filepath.Join(deviceRoot, "WuMode", "projects", after.String())
	if err := save(profilePath(slot, native), profile{
		Origin: server.URL, Project: after, Native: native, Token: after.String(), Roots: initTestCert(t, server),
	}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"init", "--project-id", after.String(), "--relink"}, dir, native, nil, &out); err != nil {
		t.Fatalf("relink: %v\n%s", err, out.String())
	}
	config, err := readProjectConfig(projectConfigPath(root))
	if err != nil || config.ProjectID != after.String() {
		t.Fatalf("relinked config: %+v %v", config, err)
	}
}

func TestInitUsesDSHSessionFromEnvironment(t *testing.T) {
	dir := t.TempDir()
	label := "session-" + uuid.NewString()
	native := mappedNative("dsh", label)
	project, device := uuid.New(), uuid.New()
	scopes := map[string]bool{
		"read": true, "plan:write": true, "claim": true,
		"execution:start": true, "execution:report": true, "execution:complete": true,
	}
	server := initTestHub(t, native, device, scopes, "")
	defer server.Close()
	if err := save(devicePath(deviceDir(dir, device)), profile{
		Origin: server.URL, Project: project, Token: project.String(), Roots: initTestCert(t, server),
	}); err != nil {
		t.Fatal(err)
	}
	root := initTestGit(t)
	t.Chdir(root)
	t.Setenv("DSH_SESSION_ID", label)
	t.Setenv("WUMODE_SESSION_ID", "")
	t.Setenv("WITCHUP_SESSION_ID", "")
	t.Setenv("CODEX_THREAD_ID", "")
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "")
	t.Setenv("CODEBUDDY_SESSION_ID", "")
	var out bytes.Buffer
	if err := run([]string{"init"}, dir, "", nil, &out); err != nil {
		t.Fatalf("DSH init: %v\n%s", err, out.String())
	}
	var result initResult
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Status != "ready" || result.ProjectID != project.String() {
		t.Fatalf("unexpected DSH init result: %s", out.String())
	}
	out.Reset()
	if err := run([]string{"next"}, dir, "", nil, &out); err != nil {
		t.Fatalf("DSH next: %v\n%s", err, out.String())
	}
	var next nextResult
	if json.Unmarshal(out.Bytes(), &next) != nil || next.Tickets[0].Key != "WI-7" {
		t.Fatalf("unexpected DSH next result: %s", out.String())
	}
}

func TestExplicitBindingChanges(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	device, a, b := uuid.New(), uuid.New(), uuid.New()
	server := initTestHub(t, native, device, map[string]bool{"read": true, "plan:write": true, "claim": true, "execution:start": true, "execution:report": true, "execution:complete": true}, "blocked")
	defer server.Close()
	root := initTestGit(t)
	t.Chdir(root)
	base := deviceDir(dir, device)
	for _, id := range []uuid.UUID{a, b} {
		slot := productJoin(base, "projects", id.String())
		if err := save(devicePath(slot), profile{Origin: server.URL, Project: id, Token: id.String(), Roots: initTestCert(t, server)}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id uuid.UUID, want string, ok bool, flags ...string) {
		t.Helper()
		args := []string{"init", "--show-binding"}
		if id != uuid.Nil {
			args = append([]string{"--device", device.String(), "--project", id.String(), "init", "--non-interactive", "--project-id", id.String()}, flags...)
		}
		var out bytes.Buffer
		err := run(args, dir, native, nil, &out)
		var got initResult
		if (err == nil) != ok || json.Unmarshal(out.Bytes(), &got) != nil || got.Status != want {
			t.Fatalf("%v wanted %s: %v %s", args, want, err, out.String())
		}
	}
	check(uuid.Nil, "unbound", true)
	check(a, "ready", true)
	check(uuid.Nil, "bound", true)
	check(b, "binding_exists", false)
	check(b, "binding_changed", false, "--unlink")
	check(b, "binding_changed", false, "--relink", "--expected-project-id", uuid.NewString())
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(child)
	check(a, "invalid_config", false, "--unlink")
	check(uuid.Nil, "invalid_config", false)
	t.Chdir(root)
	check(b, "ready", true, "--relink", "--expected-project-id", a.String())
	check(b, "unlinked", true, "--unlink")
	check(uuid.Nil, "unbound", true)
	check(a, "ready", true)
	if err := saveExecution(productJoin(base, "projects", a.String()), executionState{Execution: uuid.New(), TicketKey: "WI-7", Project: a, Checkout: root, Device: device}); err != nil {
		t.Fatal(err)
	}
	check(a, "active_execution", false, "--unlink")
	check(b, "active_execution", false, "--relink", "--expected-project-id", a.String())
	check(uuid.Nil, "bound", true)
}
