package main

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupAliasAndBaseline(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if _, e := runTool(dir, "git", args...); e != nil {
			t.Fatal(args, e)
		}
	}
	git("init", "-b", "main")
	git("remote", "add", "origin", "https://github.com/zxy920319/WuMode-Hub.git")
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(".wumode/project.yaml", "project_slug: wumode-hub\n")
	write(".witchup/project.yaml", "project_slug: witchup-hub\n")
	const outside = "\ufeffPersonal private words\r\nLocal test instructions\n"
	write("AGENTS.md", outside)
	command := func(args ...string) (string, error) {
		var b bytes.Buffer
		e := workflowHintCommand(dir, append([]string{"--project-id", hubProjectID}, args...), &b)
		if strings.Contains(b.String(), "private words") {
			t.Fatal("leaked owner text")
		}
		return b.String(), e
	}
	plan := func(changed bool) string {
		t.Helper()
		raw, e := command("--plan")
		var v struct {
			Plan    string
			Changed bool
			Project string `json:"project_id"`
			Diff    entryDiff
		}
		if e != nil || json.Unmarshal([]byte(raw), &v) != nil || v.Project != hubProjectID || v.Plan == "" || v.Changed != changed || v.Diff.Proposed == "" {
			t.Fatal(e, raw)
		}
		return v.Plan
	}
	first := plan(true)
	write("AGENTS.md", outside+"concurrent")
	if _, e := command("--apply", first); e == nil {
		t.Fatal("overwrote concurrent edit")
	}
	write("AGENTS.md", outside)
	if _, e := command("--apply", plan(true)); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if e != nil || !bytes.HasPrefix(data, []byte(outside)) || strings.Count(string(data), instructionStart) != 1 || !strings.Contains(string(data), "README.md") {
		t.Fatal("lost content")
	}
	second := plan(false)
	if _, e := command("--apply", second); e != nil {
		t.Fatal(e)
	}
	git("add", "AGENTS.md")
	git("-c", "user.name=test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false", "commit", "-m", "fixture")
	for _, bad := range []string{
		outside, string(data) + instructionStart, string(data) + "<!-- wumode:start -->\n<!-- wumode:end -->",
		strings.Replace(string(data), "README.md", "private words", 1),
		strings.Replace(string(data), instructionStart, "", 1),
		strings.Replace(string(data), instructionEnd, "<!-- witchup:end -->", 1),
		"<!-- wumode:start -->\nprivate words\n<!-- wumode:end -->",
		"<!-- witchup:start -->\nprivate words\n<!-- witchup:end -->",
	} {
		write("AGENTS.md", bad)
		if _, e := command("--plan"); e == nil || !strings.Contains(e.Error(), "AGENTS.md") || strings.Contains(e.Error(), "private words") {
			t.Fatal("bad diagnostic", e)
		}
		if _, e := command("--apply", second); e == nil {
			t.Fatal("accepted invalid markers")
		}
		saved, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
		if string(saved) != bad {
			t.Fatal("changed conflict")
		}
	}
	write("AGENTS.md", string(data))
	git("remote", "set-url", "origin", "https://github.com/example/other.git")
	if _, e := command("--plan"); e == nil {
		t.Fatal("unrelated slug")
	}
	git("remote", "remove", "origin")
	if _, e := command("--plan"); e == nil {
		t.Fatal("unverified alias")
	}
	write(".wumode/project.yaml", "project_id: "+hubProjectID+"\nproject_slug: wumode-hub")
	plan(false)
	write(".witchup/project.yaml", "project_id: "+uuid.NewString()+"\nproject_slug: witchup-hub")
	plan(false) // Retired files never supply identity or grants.
	write(".wumode/config.json", `{"schema_version":1,"hub_url":"https://hub.example","project_id":"`+uuid.NewString()+`"}`)
	if e := workflowHintCommand(dir, []string{"--plan"}, io.Discard); e == nil {
		t.Fatal("mixed projects")
	}
}
func TestSetupKnownUpgradeAndPrivacy(t *testing.T) {
	prefix, suffix := "owner\r\n", "\r\nLocal build\n"
	previous, _, ok := strings.Cut(workflowHint, "\n- Offline,")
	if !ok {
		t.Fatal("fixture")
	}
	block := strings.ReplaceAll(instructionStart+"\n"+previous+"\n"+instructionEnd, "\n", "\r\n")
	next, d, e := planEntry([]byte(prefix+block+suffix), workflowHint)
	if e != nil || d.Action != "replace" || d.Baseline != "cli-clarify" || string(next) != prefix+d.Addition+suffix {
		t.Fatal(e, d)
	}
	if again, _, e := planEntry(next, workflowHint); e != nil || !bytes.Equal(again, next) {
		t.Fatal("repeat changed file")
	}
	p := projectSetup{Name: "private words", Goal: "private words"}
	if json.Unmarshal([]byte(`{"Principles":[{"Title":"private words"}]}`), &p) != nil {
		t.Fatal("fixture")
	}
	for _, s := range templates(p) {
		if strings.Contains(s, "private words") {
			t.Fatal("private text copied")
		}
	}
}
