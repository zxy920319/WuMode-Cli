package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuideIsolation(t *testing.T) {
	topics, err := guideTopics()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range strings.Fields("access recovery project relocation planning execution resume delegation milestone completion delivery handoff calendar ideas files memory maintenance charter work review deck automation prompts") {
		var b strings.Builder
		if err = run([]string{"guide", key}, "", "", nil, &b); err != nil || b.String() != topics[key] || b.Len() == 0 || strings.Contains(b.String(), "<!-- topic") {
			t.Fatal(key, err)
		}
	}
	if strings.Contains(topics["execution"], "goal.evidence") || !strings.Contains(topics["charter"], "local-charter") {
		t.Fatal("topics merged")
	}
	if guideCommand([]string{"../SKILL.md"}, io.Discard) == nil {
		t.Fatal("unknown topic")
	}
}
func TestWuModeTurnInstructions(t *testing.T) {
	home := t.TempDir()
	if err := skillCommand(home, []string{"sync"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".agents", "skills")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Each WuMode skill can be loaded independently of the main entry.
	const rule = "Per prompt `wumode --turn new …` then latest `--turn ID` (+ joins parallel IDs). Append final total line if present."
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "wumode") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name(), skillFile))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Count(text, rule) != 1 || strings.Contains(text, "送入模型") ||
			strings.Contains(text, "字符数暂不可用") {
			t.Errorf("%s must reuse the turn and append only measured output", entry.Name())
		}
	}
}

func TestInventoryReadOnly(t *testing.T) {
	home := t.TempDir()
	for _, s := range []string{"status", "diff", "sync --check", "verify"} {
		err := skillCommand(home, strings.Fields(s), io.Discard)
		if (err != nil) != (s == "verify") {
			t.Fatal(s, err)
		}
	}
	if files, err := os.ReadDir(home); err != nil || len(files) != 0 {
		t.Fatal("read created files")
	}
	if err := skillCommand(home, []string{"sync"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := skillCommand(home, []string{"verify"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".agents", "skills")
	entries, _ := os.ReadDir(dir)
	if len(entries) != 10 {
		t.Fatal(len(entries))
	}
	p := filepath.Join(dir, "wumode-tasks", skillFile)
	for state, data := range map[string]string{"custom": "edited", "damaged": "", "incompatible": "---\nname: different\n---\nbody"} {
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		r, err := inspectSkills(home, "wumode-tasks")
		if err != nil || r.Current || r.Files[len(r.Files)-1].Status != state {
			t.Fatal(state, r, err)
		}
		if err = skillCommand(home, []string{"sync"}, io.Discard); !errors.Is(err, modified) {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(p); err != nil || string(got) != data {
			t.Fatal(state)
		}
	}
}
func TestOfficialMigration(t *testing.T) {
	for _, tc := range []struct{ rev, name, file string }{
		{"429827cf", "wumode-project", skillFile},
		{"8ef6c611", "wumode-tasks", skillFile},
		{"d387d652", "wumode-project", "guide.md"},
		{"e4eee4c4", "wumode-tasks", "guide.md"}, {"3202c7a0", "ticket-rubric", skillFile}, {"2c3e4088", "wumode-desktop", skillFile},
		{"d1262a0e", "wumode-project", skillFile}, {"d1262a0e", "wumode-deck", skillFile},
		{"d387d652", "wumode-project", skillFile}, {"d387d652", "wumode-tasks", "guide.md"}, {"d387d652", "wumode-tasks", skillFile},
		{"d387d652", "wumode-memory", skillFile}, {"d387d652", "wumode-ideas", skillFile}, {"d1262a0e", "wumode-tasks", skillFile}} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := exec.Command("git", "show", tc.rev+":cmd/wumode/skills/"+tc.name+"/"+tc.file).Output()
			if err != nil {
				t.Skip("shallow checkout")
			}
			home := t.TempDir()
			d := filepath.Join(home, ".agents", "skills", tc.name)
			if err = os.MkdirAll(d, 0700); err != nil {
				t.Fatal(err)
			}
			if !previousSkillFile(tc.name, tc.file, data) || previousSkillFile(tc.name, tc.file, append(data, 'x')) {
				t.Fatal("revision mismatch")
			}
			if err = os.WriteFile(filepath.Join(d, tc.file), data, 0600); err != nil {
				t.Fatal(err)
			}
			for _, action := range []string{"sync", "verify", "sync"} {
				target := tc.name
				if target == "wumode-desktop" {
					target = "wumode-deck"
				}
				if err = skillCommand(home, []string{action, target}, io.Discard); err != nil {
					t.Fatal(err)
				}
			}
			backups, _ := filepath.Glob(filepath.Join(d, "*.bak"))
			if len(backups) != 1 {
				t.Fatal("missing backup")
			}
		})
	}
}
func TestRepairInterruptedSkillSync(t *testing.T) {
	home := t.TempDir()
	sync := func() error { return skillCommand(home, []string{"sync", "wumode-tasks"}, io.Discard) }
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".agents", "skills", "wumode-tasks")
	if err := os.Rename(filepath.Join(dir, skillFile), filepath.Join(dir, "previous-simulated.bak")); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if err := skillCommand(home, []string{"verify", "wumode-tasks"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "previous-simulated.bak")); err != nil {
		t.Fatal(err)
	}
}
