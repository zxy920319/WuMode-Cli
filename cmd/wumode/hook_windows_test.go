package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func hookTestHub(t *testing.T, native string) (dir, root, project string, serverURL string) {
	t.Helper()
	dir = t.TempDir()
	projectID, device := uuid.New(), uuid.New()
	scopes := map[string]bool{
		"read": true, "plan:write": true, "claim": true,
		"execution:start": true, "execution:report": true, "execution:complete": true,
	}
	server := initTestHub(t, native, device, scopes, "")
	t.Cleanup(server.Close)
	if err := save(devicePath(deviceDir(dir, device)), profile{
		Origin: server.URL, Project: projectID, Token: projectID.String(), Roots: initTestCert(t, server),
	}); err != nil {
		t.Fatal(err)
	}
	return dir, initTestGit(t), projectID.String(), server.URL
}

func TestCursorHookInitializesAndReturnsOnlyShortPointer(t *testing.T) {
	raw := "conversation-" + uuid.NewString()
	id, err := hookIdentity("cursor", raw)
	if err != nil {
		t.Fatal(err)
	}
	dir, root, project, _ := hookTestHub(t, id.Native)
	input, _ := json.Marshal(map[string]any{
		"hook_event_name": "sessionStart",
		"conversation_id": raw,
		"cwd":             root,
		"workspace_roots": []string{root},
	})
	var out bytes.Buffer
	if err := run([]string{"hook", "session-start", "--harness", "cursor"}, dir, "", bytes.NewReader(input), &out); err != nil {
		t.Fatalf("hook: %v\n%s", err, out.String())
	}
	var response map[string]string
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("cursor hook stdout is not JSON: %v\n%s", err, out.String())
	}
	if len(response) != 1 || response["additional_context"] == "" {
		t.Fatalf("cursor response envelope must contain only additional_context: %s", out.String())
	}
	context := response["additional_context"]
	if !strings.Contains(context, "WuMode ready: project_id="+project) ||
		!strings.Contains(context, "wumode --session cursor:"+raw+" next") {
		t.Fatalf("pointer = %q", context)
	}
	config, err := readProjectConfig(projectConfigPath(root))
	if err != nil || config.ProjectID != project {
		t.Fatalf("project config: %+v %v", config, err)
	}
}

func TestDSHHookInitializesFromExplicitSessionAndCwd(t *testing.T) {
	session := "session-" + uuid.NewString()
	id, err := hookIdentity("dsh", session)
	if err != nil {
		t.Fatal(err)
	}
	dir, root, project, _ := hookTestHub(t, id.Native)
	var out bytes.Buffer
	if err := run([]string{"hook", "session-start", "--harness", "dsh", "--agent-session", session, "--cwd", root}, dir, "", nil, &out); err != nil {
		t.Fatalf("hook: %v\n%s", err, out.String())
	}
	var response hookResult
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("dsh hook stdout is not JSON: %v\n%s", err, out.String())
	}
	if response.Status != "ready" || response.ProjectID != project || response.Next != "wumode next" ||
		!strings.Contains(response.AdditionalContext, "WuMode ready: project_id="+project) {
		t.Fatalf("dsh hook result = %+v", response)
	}
	config, err := readProjectConfig(projectConfigPath(root))
	if err != nil || config.ProjectID != project {
		t.Fatalf("project config: %+v %v", config, err)
	}
}

func TestCursorHookFailureIsNonBlockingButExplicit(t *testing.T) {
	dir := t.TempDir()
	root := initTestGit(t)
	input, _ := json.Marshal(map[string]any{"conversation_id": "conversation-unbound", "cwd": root})
	var out bytes.Buffer
	if err := run([]string{"hook", "session-start", "--harness", "cursor"}, dir, "", bytes.NewReader(input), &out); err != nil {
		t.Fatalf("hook should not fail the harness on an init failure: %v\n%s", err, out.String())
	}
	var response map[string]string
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("cursor failure response: %v\n%s", err, out.String())
	}
	if len(response) != 1 || !strings.Contains(response["additional_context"], "WuMode not ready: status=") {
		t.Fatalf("failure context = %s", out.String())
	}
}

func TestCursorHookRejectsMissingSession(t *testing.T) {
	root := initTestGit(t)
	input, _ := json.Marshal(map[string]any{"cwd": root})
	var out bytes.Buffer
	if err := run([]string{"hook", "session-start", "--harness", "cursor"}, t.TempDir(), "", bytes.NewReader(input), &out); err == nil {
		t.Fatal("hook accepted a payload without a session id")
	}
}
