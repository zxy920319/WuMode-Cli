package main

import (
	"io/fs"
	"strings"
	"testing"
)

func TestClarifyEntry(t *testing.T) {
	var out strings.Builder
	if err := guideCommand([]string{"clarify"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"brief --intent clarify", "ONE concrete question", "ordinary chat", "defer", "explicit authorization", "Never interpret silence"} {
		if !strings.Contains(out.String(), term) {
			t.Fatal(term)
		}
	}
	skill, err := fs.ReadFile(modules, "skills/wumode-project/SKILL.md")
	if err != nil || !strings.Contains(string(skill), "guide clarify") || !strings.Contains(workflowHint, "guide clarify") {
		t.Fatal("unreachable clarification")
	}
}

func TestDecisionGuides(t *testing.T) {
	for topic, trigger := range map[string]string{"design-principles": "exception", "project-goals": "baseline", "empirical-research": "stopping rule", "decisions": "For a lookup"} {
		var b strings.Builder
		if err := guideCommand([]string{topic}, &b); err != nil || !strings.Contains(b.String(), trigger) || strings.Count(b.String(), "## ") != 1 {
			t.Fatal(topic, err)
		}
		if topic != "decisions" {
			for _, ref := range []string{"guidance.sources", "shared_charter", "memory local-charter"} {
				if !strings.Contains(b.String(), ref) {
					t.Fatal(topic, ref)
				}
			}
		}
	}
	for _, name := range []string{"ideas", "project", "tasks", "memory"} {
		data, err := fs.ReadFile(modules, "skills/wumode-"+name+"/SKILL.md")
		if err != nil || !strings.Contains(string(data), "guide decisions") {
			t.Fatal(name, err)
		}
	}
	var missing strings.Builder
	if guideCommand([]string{"unknown-research-guide"}, &missing) == nil || missing.Len() > 0 {
		t.Fatal("missing topic returned unrelated advice")
	}

}
