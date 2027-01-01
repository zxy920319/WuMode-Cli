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

func TestDecisionRoute(t *testing.T) {
	for intent, topic := range map[string]string{"idea": "design-principles", "review": "project-goals", "retro": "empirical-research"} {
		if !strings.Contains(briefFocus[intent], topic) {
			t.Fatal(intent)
		}
		var compact strings.Builder
		if err := compactBrief(wireJSON(summaryFields{"verified": summaryFields{"intent": intent}}), &compact); err != nil || !strings.Contains(compact.String(), topic) {
			t.Fatal("lost guide in compact mode", topic, err)
		}
	}
	var compact strings.Builder
	if err := compactBrief([]byte(`{"source":"board.overview","verified":{"clarification":{"action":"review_sources"}},"next":"Recover access"}`), &compact); err != nil || !strings.Contains(compact.String(), "Recover access") {
		t.Fatal("lost recovery", err)
	}
}

func TestDecisionGuides(t *testing.T) {
	topics, err := guideTopics()
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"Charter", "Instructions", "Spec", "observable acceptance", "source and revision", "exceptions"} {
		if !strings.Contains(topics["decisions"], field) {
			t.Fatal("missing writing guidance", field)
		}
	}
	if strings.Contains(topics["execution"], "ticket move") || !strings.Contains(topics["execution"], "wumode work") || !strings.Contains(topics["planning"], "ticket move") {
		t.Fatal("wrong task phase")
	}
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
