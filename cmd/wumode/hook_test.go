package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHookCatalogIsSingleTraceableSource(t *testing.T) {
	catalog, err := loadHookCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if catalog.SchemaVersion != 1 {
		t.Fatalf("schema_version=%d", catalog.SchemaVersion)
	}
	seen := map[string]bool{}
	external := 0
	for _, h := range catalog.Harnesses {
		if h.ID == "" || h.Label == "" || h.Kind == "" || h.AdapterStatus == "" || h.Source == "" {
			t.Fatalf("incomplete harness row: %+v", h)
		}
		if seen[h.ID] {
			t.Fatalf("duplicate harness %q", h.ID)
		}
		seen[h.ID] = true
		if h.ID != "dsh" {
			external++
		}
		implemented := h.AdapterStatus == "implemented"
		if implemented && (h.SessionStartEvent == nil || *h.SessionStartEvent == "") {
			t.Fatalf("implemented harness %q has no session-start event", h.ID)
		}
	}
	if external < 8 || !seen["dsh"] {
		t.Fatalf("external=%d dsh=%v", external, seen["dsh"])
	}
	var raw struct {
		Upstream struct {
			Repository string `json:"repository"`
			Version    string `json:"version"`
			Commit     string `json:"commit"`
		} `json:"upstream"`
	}
	if json.Unmarshal(hookCatalogData, &raw) != nil {
		t.Fatal("embedded catalog is not valid JSON")
	}
	upstream := raw.Upstream
	if upstream.Repository == "" || upstream.Version == "" || len(upstream.Commit) != 40 {
		t.Fatalf("incomplete upstream provenance: %+v", upstream)
	}
}

func TestHookListExposesCatalog(t *testing.T) {
	var out bytes.Buffer
	if err := hookCommand([]string{"list"}, t.TempDir(), nil, &out); err != nil {
		t.Fatal(err)
	}
	var catalog hookCatalog
	if err := json.Unmarshal(out.Bytes(), &catalog); err != nil {
		t.Fatalf("hook list is not JSON: %v", err)
	}
	if len(catalog.Harnesses) == 0 {
		t.Fatal("hook list returned no harnesses")
	}
}

func TestDSHPluginBundleIsPresentAndDeclared(t *testing.T) {
	root := filepath.Join("..", "..", "integrations", "dsh", "wumode-session")
	for _, name := range []string{"package.json", "cordis.patch.yml", "index.js", "locale/en.json", "locale/zh.json", "icon.svg", "docs/DETAIL.md"} {
		if info, err := os.Stat(filepath.Join(root, name)); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("DSH bundle missing %s: %v", name, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Name string `json:"name"`
		DSH  struct {
			Bundle struct {
				Patch string `json:"patch"`
			} `json:"bundle"`
		} `json:"dsh"`
	}
	if json.Unmarshal(raw, &manifest) != nil || manifest.Name == "" || manifest.DSH.Bundle.Patch == "" {
		t.Fatalf("invalid DSH bundle manifest: %s", raw)
	}
	index, err := os.ReadFile(filepath.Join(root, "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"agent/created", "agent.inject", "hook", "session-start", "--harness", "'dsh'"} {
		if !strings.Contains(string(index), term) {
			t.Fatalf("DSH adapter does not contain %q", term)
		}
	}
}

func TestCursorAndExplicitSessionResolveTheSameIdentity(t *testing.T) {
	raw := "conversation-123"
	direct, err := hookIdentity("cursor", raw)
	if err != nil {
		t.Fatal(err)
	}
	fromPointer, err := identityFrom("generic", "--session", "cursor:"+raw)
	if err != nil {
		t.Fatal(err)
	}
	if direct.Agent != "cursor" || fromPointer.Agent != "cursor" || direct.Native != fromPointer.Native {
		t.Fatalf("direct=%+v fromPointer=%+v", direct, fromPointer)
	}
}

func TestDSHHookIdentityMatchesExistingEnvironmentMapping(t *testing.T) {
	session := "session-" + "0d66d61e-6b6f-4f6a-914c-43d18a7e4d82"
	got, err := hookIdentity("dsh", session)
	if err != nil {
		t.Fatal(err)
	}
	env, found, err := resolveDSHEnv(func(name string) string {
		if name == "DSH_SESSION_ID" {
			return session
		}
		return ""
	})
	if err != nil || !found {
		t.Fatalf("resolveDSHEnv found=%v err=%v", found, err)
	}
	if got.Native != env.Native || got.Agent != "dsh" {
		t.Fatalf("hook=%+v env=%+v", got, env)
	}
}

func TestMultiRootDoesNotPickFirst(t *testing.T) {
	var out bytes.Buffer
	err := hookCommand([]string{"session-start", "--harness", "cursor"}, t.TempDir(), strings.NewReader(`{"conversation_id":"safe","workspace_roots":["a","b"]}`), &out)
	if err != nil || !strings.Contains(out.String(), "multiple workspace roots") {
		t.Fatal(err, out.String())
	}
}
func TestCursorConflictingWorkspaceHints(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	for _, tc := range []struct {
		cwd       string
		roots     []string
		ambiguous bool
	}{
		{root, []string{root, other}, true},
		{other, []string{root}, true},
		{".", nil, true},
		{root, []string{"."}, true},
		{filepath.Join(root, "pkg"), []string{root}, false},
		{"", []string{root}, false},
	} {
		raw, _ := json.Marshal(hookPayload{ConversationID: "safe", Cwd: tc.cwd, WorkspaceRoots: tc.roots})
		_, err := parseHookPayload("cursor", "", "", bytes.NewReader(raw))
		if tc.ambiguous && !errors.Is(err, errAmbiguous) || !tc.ambiguous && err != nil {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestCursorFollowups(t *testing.T) {
	saved := activeSession
	defer func() { activeSession = saved }()
	activeSession, _ = identityFrom("cursor", "--session", "test-23")
	for _, action := range []string{"prepare WI-7", "start WI-7", "next"} {
		if sessionCommand(activeSession.Native, "wumode "+action) != "wumode --session cursor:test-23 "+action {
			t.Fatal(action)
		}
	}
}
func TestHookFailureDoesNotPretendReady(t *testing.T) {
	result := makeHookResult("cursor", "conversation-1", initResult{
		Status: "offline",
		Next:   "check Hub connectivity and rerun wumode init",
	}, false, errors.New("offline"))
	if !strings.Contains(result.Next, "wumode --session cursor:conversation-1 init") {
		t.Fatal(result.Next)
	}
	if !strings.Contains(result.AdditionalContext, "WuMode not ready: status=offline") {
		t.Fatalf("failure text = %q", result.AdditionalContext)
	}
	if result.Status == "ready" {
		t.Fatalf("failure result = %+v", result)
	}
	withCommand := makeHookResult("cursor", "conversation-1", initResult{Status: "offline", Next: "wumode init"}, false, errors.New("offline"))
	if !strings.Contains(withCommand.Next, "wumode --session cursor:conversation-1 init") {
		t.Fatalf("command next did not keep the explicit session prefix: %+v", withCommand)
	}
	if utf8.RuneCountInString(result.AdditionalContext) > hookContextLimit {
		t.Fatalf("context exceeds limit: %d", utf8.RuneCountInString(result.AdditionalContext))
	}
	tooLong := makeHookResult("cursor", "conversation-1", initResult{Status: "denied", Next: strings.Repeat("长", 2000)}, false, errors.New("x"))
	if utf8.RuneCountInString(tooLong.AdditionalContext) != hookContextLimit {
		t.Fatalf("truncated length = %d", utf8.RuneCountInString(tooLong.AdditionalContext))
	}
}

func TestHookRejectsUnknownOrUnimplementedHarness(t *testing.T) {
	var out bytes.Buffer
	if err := hookCommand([]string{"session-start", "--harness", "nope"}, t.TempDir(), nil, &out); err == nil {
		t.Fatal("unknown harness accepted")
	}
	if err := hookCommand([]string{"session-start", "--harness", "claude"}, t.TempDir(), nil, &out); err == nil {
		t.Fatal("catalogued harness was reported as implemented")
	}
}

func TestSafeHookSession(t *testing.T) {
	for _, value := range []string{"abc", "session-123", "conversation_abc.1", "cursor:abc"} {
		if got, ok := safeHookSession(value); !ok || got != value {
			t.Fatalf("valid session %q rejected", value)
		}
	}
	for _, value := range []string{"", "has space", "line\nbreak", ";pwsh", "../x"} {
		if _, ok := safeHookSession(value); ok {
			t.Fatalf("unsafe session %q accepted", value)
		}
	}
}
func TestMemoryPointerOnlyAfterBinding(t *testing.T) {
	for _, harness := range []string{"cursor", "dsh"} {
		result := makeHookResult(harness, "sample", initResult{Status: "ready"}, true, nil)
		if !strings.Contains(result.AdditionalContext, "wumode-memory") || !strings.Contains(result.AdditionalContext, "never blocks") || utf8.RuneCountInString(result.AdditionalContext) > 800 {
			t.Fatal(result)
		}
		failed := makeHookResult(harness, "sample", initResult{}, false, errors.New("offline"))
		if strings.Contains(failed.AdditionalContext, "wumode-memory") {
			t.Fatal("unbound hook")
		}
	}
}
