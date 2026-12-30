package main

import (
	"io/fs"
	"strings"
	"testing"
)

func TestDecisionGuides(t *testing.T) {
	for topic, trigger := range map[string]string{"design-principles": "exception", "project-goals": "baseline", "empirical-research": "stopping rule", "decisions": "For a lookup"} {
		var b strings.Builder
		if err := guideCommand([]string{topic}, &b); err != nil || !strings.Contains(b.String(), trigger) || strings.Count(b.String(), "## ") != 1 {
			t.Fatal(topic, err)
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
