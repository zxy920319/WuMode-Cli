package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkill(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".agents", "skills", "wumode")
	path := filepath.Join(dir, skillFile)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := func(action string) error { return manageSkill(home, action, io.Discard) }
	verify := func(file, want string) {
		t.Helper()
		data, err := os.ReadFile(file)
		must(err)
		if string(data) != want {
			t.Fatal("unexpected contents")
		}
	}
	must(run("install"))
	must(run("install"))
	must(run("update"))
	verify(path, skillCurrent)
	for _, data := range []string{"user content", skillV1 + "edit", skillCurrent + "edit", ""} {
		must(os.WriteFile(path, []byte(data), 0600))
		for _, action := range []string{"install", "update"} {
			if !errors.Is(run(action), modified) {
				t.Fatal("accepted modified skill")
			}
			verify(path, data)
		}
	}
	must(os.WriteFile(path, []byte(skillV1), 0600))
	must(run("update"))
	verify(path, skillCurrent)
	backups, err := filepath.Glob(filepath.Join(dir, "*.bak"))
	must(err)
	if len(backups) != 1 {
		t.Fatal("missing rollback copy")
	}
	verify(backups[0], skillV1)
	must(os.WriteFile(path, []byte(skillV2), 0600))
	must(run("update"))
	verify(path, skillCurrent)
}

func TestSkillRejectsLink(t *testing.T) {
	home := t.TempDir()
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(home, ".agents")); err != nil {
		t.Skip("symlink unavailable")
	}
	if !errors.Is(manageSkill(home, "install", io.Discard), modified) {
		t.Fatal("followed directory link")
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatal("link target modified")
	}
}

func TestSyncSkill(t *testing.T) {
	home := t.TempDir()
	base := filepath.Join(home, ".agents", "skills")
	legacy := filepath.Join(base, "witchup-remote")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(legacy, skillFile)
	for _, data := range []string{"edited", skillV3} {
		if err := os.WriteFile(old, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		err := manageSkill(home, "sync", io.Discard)
		if data == "edited" {
			b, _ := os.ReadFile(old)
			if !errors.Is(err, modified) || string(b) != data {
				t.Fatal("lost edits")
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if err := manageSkill(home, "sync", io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("legacy active")
	}
	backups, _ := filepath.Glob(filepath.Join(legacy, "*.bak"))
	if len(backups) != 1 {
		t.Fatal("backup missing")
	}
	b, _ := os.ReadFile(backups[0])
	if string(b) != skillV3 {
		t.Fatal("backup changed")
	}
	b, _ = os.ReadFile(filepath.Join(base, "wumode", skillFile))
	if string(b) != skillCurrent {
		t.Fatal("missing unified skill")
	}
	for _, file := range []string{"wumode-tasks/guide.md", "wumode/SKILL.md"} {
		body, err := os.ReadFile(filepath.Join(base, file))
		if err != nil {
			t.Fatal(err)
		}
		if file == "wumode/SKILL.md" {
			if !bytes.Contains(body, []byte("guide handoff")) {
				t.Fatal("missing handoff route")
			}
			var handoff strings.Builder
			if err = guideCommand([]string{"handoff"}, &handoff); err != nil {
				t.Fatal(err)
			}
			body = []byte(handoff.String())
		}
		for _, required := range []string{"compile-context", `"mode":"full"`, `"mode":"preview"`, "64000", "include_shared", `"memory":"off"`, "citations", "sources", "ack", "history"} {
			if !bytes.Contains(body, []byte(required)) {
				t.Errorf("%s missing handoff guidance for %s", file, required)
			}
		}
	}
}

// Exercise the exact bundled files without shipping duplicate copies in the
// binary. A source archive or shallow checkout may lack this Git object.
func TestSkillUpgradeFromCC08(t *testing.T) {
	const revision = "7a784ba6c1b1c303029e85045d429cfda5fb40cb"
	if exec.Command("git", "cat-file", "-e", revision+"^{commit}").Run() != nil {
		t.Skip("CC-08 revision unavailable")
	}
	for _, file := range []struct{ name, leaf, source string }{
		{"wumode", skillFile, "cmd/wumode/SKILL.md"},
		{"wumode-tasks", "guide.md", "cmd/wumode/skills/wumode-tasks/guide.md"},
	} {
		t.Run(file.name, func(t *testing.T) {
			original, err := exec.Command("git", "cat-file", "blob", revision+":"+file.source).Output()
			if err != nil {
				t.Fatal(err)
			}
			home := t.TempDir()
			if err := manageSelection(home, "sync", file.name, io.Discard); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(home, ".agents", "skills", file.name)
			path := filepath.Join(dir, file.leaf)
			current, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			check := func(want string) {
				t.Helper()
				status, err := skillStatus(home, file.name, file.leaf, string(current))
				if err != nil || status != want {
					t.Fatalf("status %s, want %s, error %v", status, want, err)
				}
			}
			for _, old := range [][]byte{original, bytes.ReplaceAll(original, []byte("\n"), []byte("\r\n"))} {
				if err := os.WriteFile(path, old, 0600); err != nil {
					t.Fatal(err)
				}
				check("updatable")
			}
			if err := manageSelection(home, "update", file.name, io.Discard); err != nil {
				t.Fatal(err)
			}
			check("current")
			backs, err := filepath.Glob(filepath.Join(dir, "previous-*.bak"))
			if err != nil || len(backs) != 1 {
				t.Fatal("missing original backup", err)
			}
			if backup, err := os.ReadFile(backs[0]); err != nil || !bytes.Equal(backup, bytes.ReplaceAll(original, []byte("\n"), []byte("\r\n"))) {
				t.Fatal("backup differs from installed file")
			}
			edited := append(original, []byte("local edit")...)
			if err := os.WriteFile(path, edited, 0600); err != nil {
				t.Fatal(err)
			}
			check("protected")
			if err := manageSelection(home, "sync", file.name, io.Discard); !errors.Is(err, modified) {
				t.Fatal("accepted local edit")
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, edited) {
				t.Fatal("local edit changed")
			}
		})
	}
}

func TestOptionalSkills(t *testing.T) {
	home := t.TempDir()
	const name = "wumode-tasks"
	run := func(action, name string) error { return manageSelection(home, action, name, io.Discard) }
	if err := run("list", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("inventory wrote files")
	}
	if err := run("sync", "../escape"); !errors.Is(err, invalid) {
		t.Fatal(err)
	}
	if err := run("install", name); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, ".agents", "skills")
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != name {
		t.Fatal("unexpected install", err)
	}
	if err := run("update", name); err != nil {
		t.Fatal(err)
	}
	guide := filepath.Join(root, name, "guide.md")
	if err := os.WriteFile(guide, []byte("local notes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run("sync", ""); !errors.Is(err, modified) {
		t.Fatal("overwrote edits", err)
	}
	if data, err := os.ReadFile(guide); err != nil || string(data) != "local notes" {
		t.Fatal("lost edits")
	}
	if status, err := skillStatus(home, name, "guide.md", "builtin"); err != nil || status != "protected" {
		t.Fatal(status, err)
	}
}

func TestSkillInventory(t *testing.T) {
	home := t.TempDir()
	if err := manageSkill(home, "sync", io.Discard); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	guide, err := os.ReadFile(filepath.Join(home, ".agents", "skills", "wumode-tasks", "guide.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{
		"Goal is optional", "record the expected outcome", "specific contribution",
		"leave Goal empty", "never blocks work", "Definition of Done", "explicit human acceptance",
		"Example #138", "user-equivalent access", "HTTPS WebDAV", "goal.evidence",
	} {
		if !strings.Contains(string(guide), rule) {
			t.Errorf("synced task guide missing %q", rule)
		}
	}
	if err := manageSkill(home, "list", &out); err != nil {
		t.Fatal(err)
	}
	report, err := inspectSkills(home, "")
	if err != nil || !report.Current || strings.Count(out.String(), " current\n") != len(report.Files) {
		t.Fatal(out.String())
	}
	for _, name := range []string{"ticket-rubric/SKILL.md", "ticket-rubric/references/readiness.md", "ticket-rubric/references/scoring.md", "ticket-rubric/references/examples.md", "ticket-rubric/scripts/score.py", "ticket-rubric/agents/openai.yaml"} {
		if !strings.Contains(out.String(), name+" ") {
			t.Fatalf("missing bundled ticket-rubric file %s", name)
		}
	}
	for _, name := range []string{"tasks", "ideas", "review", "deck", "memory", "calendar", "automation", "project"} {
		if !strings.Contains(out.String(), "wumode-"+name+"/guide.md ") {
			t.Fatal(name)
		}
	}
}

func TestDoctorWritesWuModeGrant(t *testing.T) {
	var out bytes.Buffer
	if err := doctor("", "", &out); err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(out.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw["wumode_grant"] != "unconfigured" || raw["grant"] != "unconfigured" {
		t.Fatal(raw)
	}
	if _, ok := raw["witchup_grant"]; ok {
		t.Fatal("doctor still writes witchup_grant")
	}
}

func TestAccessFeedbackInAllManagedSkills(t *testing.T) {
	home := t.TempDir()
	if err := manageSkill(home, "sync", io.Discard); err != nil {
		t.Fatal(err)
	}
	var access strings.Builder
	if err := run([]string{"guide", "access"}, "", "", nil, &access); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"wumode", "wumode-deck", "wumode-ideas", "wumode-memory", "wumode-review", "wumode-tasks", "wumode-project", "wumode-calendar", "wumode-automation"} {
		entry, err := os.ReadFile(filepath.Join(home, ".agents", "skills", name, skillFile))
		if err != nil || !strings.Contains(string(entry), "guide access") {
			t.Fatal(name, err)
		}
		body := access.String()
		for _, rule := range []string{"context.actor_id", "top-level device_id", "context.business_access", "当前项目「春季计划」可用", "请到 Hub 核对是否到期或已撤销", "continuable_execution_id", "unsupported", "owner_required"} {
			if !strings.Contains(string(body), rule) {
				t.Errorf("%s missing %s", name, rule)
			}
		}
	}
}
