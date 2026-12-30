package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSetupIdentityAndSuggestions(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{".git", ".wumode"} {
		if e := os.Mkdir(filepath.Join(dir, d), 0700); e != nil {
			t.Fatal(e)
		}
	}
	write := func(name, content string) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
	}
	const id = "00000000-0000-4000-8000-000000000001"
	const other = "00000000-0000-4000-8000-000000000002"
	write(".wumode/project.yaml", "project_id: "+id)
	write("AGENTS.md", "private-token\n")
	write("README.md", "private-token go test ./...")
	var b bytes.Buffer
	if e := workflowHintCommand(dir, []string{"--suggest"}, &b); e != nil || !strings.Contains(b.String(), "README.md") || strings.Contains(b.String(), "private-token") {
		t.Fatal(e, b.String())
	}
	if e := workflowHintCommand(dir, []string{"--project-id", other, "--plan"}, io.Discard); e == nil {
		t.Fatal("wrong project")
	}
	b.Reset()
	if e := workflowHintCommand(dir, []string{"--project-id", id, "--plan"}, &b); e != nil {
		t.Fatal(e)
	}
	var v struct {
		Plan    string
		Project string `json:"project_id"`
	}
	if e := json.Unmarshal(b.Bytes(), &v); e != nil || v.Project != id || v.Plan == "" || strings.Contains(b.String(), "private-token") {
		t.Fatal(e, b.String())
	}
	write(".wumode/project.yaml", "project_id: "+other)
	if e := workflowHintCommand(dir, []string{"--project-id", id, "--apply", v.Plan}, io.Discard); e == nil {
		t.Fatal("binding changed")
	}
	write(".wumode/config.json", `{"schema_version":1,"hub_url":"https://hub.example","project_id":"`+id+`"}`)
	if e := workflowHintCommand(dir, []string{"--plan"}, io.Discard); e == nil {
		t.Fatal("conflicting identities")
	}
	raw, e := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if e != nil || string(raw) != "private-token\n" {
		t.Fatal("overwritten")
	}
	if _, err := managedContent([]byte("<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> topic"), workflowHint); err == nil {
		t.Fatal("conflict")
	}
}
func TestHookBriefFirst(t *testing.T) {
	r := makeHookResult("cursor", "safe", initResult{Status: "ready"}, true, nil)
	text := r.AdditionalContext
	if utf8.RuneCountInString(text) > 800 || !strings.Contains(text, "wumode --session cursor:safe brief --intent overview") || !strings.Contains(text, "Only for requested changes: "+r.Next) || strings.Index(text, "brief") >= strings.Index(text, r.Next) {
		t.Fatal(text)
	}
}
