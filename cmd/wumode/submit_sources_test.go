package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestSourceCoverage(t *testing.T) {
	var b bytes.Buffer
	if err := run([]string{"prompt-submit", "sources"}, t.TempDir(), "", strings.NewReader(""), &b); err != nil {
		t.Fatal(err)
	}
	var result struct{ Sources []submitSource }
	if json.Unmarshal(b.Bytes(), &result) != nil {
		t.Fatal("decode")
	}
	seen := map[string]bool{}
	for _, s := range result.Sources {
		if seen[s.Source] || s.Mode != "copy_only" || s.Reason == "" || s.Observed == "" || s.Evidence == "" || s.Identity == "" || s.Signal == "" {
			t.Fatal("invalid source", s.Source)
		}
		seen[s.Source] = true
	}
	for _, s := range strings.Fields("cursor codex-desktop codex-cli dsh-cli dsh-desktop antigravity-cli codebuddy-cli claude copilot gemini windsurf opencode") {
		if !seen[s] {
			t.Fatal("missing", s)
		}
	}
}

func TestProbeDoesNotPublish(t *testing.T) {
	for _, id := range []string{"cursor", "codebuddy-cli", "dsh-cli", "dsh-desktop"} {
		check := func(input string, reason string) {
			t.Helper()
			var b bytes.Buffer
			if err := run([]string{"prompt-submit", "inspect", id}, t.TempDir(), "", strings.NewReader(input), &b); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(b.String(), `"reason":"`+reason+`"`) || !strings.Contains(b.String(), `"published":false`) || strings.Contains(b.String(), "sensitive") {
				t.Fatal(id, "unsafe diagnostic or wrong classification")
			}
		}
		check("{", "invalid_event")
		check(strings.Repeat("x", 2<<20+1), "invalid_event")
		check(`{"cancelled":true}`, "cancelled")
		if strings.HasPrefix(id, "dsh-") {
			check(`{"event":"agent/created","agent":{"id":"sensitive"}}`, "not_user_submit")
			check(`{"event":"agent/created","agent":{}}`, "missing_identity")
			continue
		}
		event, key := "beforeSubmitPrompt", "conversation_id"
		if id == "codebuddy-cli" {
			event, key = "UserPromptSubmit", "session_id"
		}
		for _, session := range []string{"sensitive-a", "sensitive-b"} {
			input := `{"hook_event_name":"` + event + `","` + key + `":"` + session + `","generation_id":"sensitive-id","prompt":"sensitive\ntext","target_ref":"spoof"}`
			check(input, "cancellable_before_submit")
			check(input, "cancellable_before_submit")
			check(strings.Replace(input, "sensitive-id", "", 1), "missing_identity")
			check(strings.Replace(input, `sensitive\ntext`, `\n`, 1), "missing_text")
			check(strings.Replace(input, event, "sessionStart", 1), "not_user_submit")
		}
	}
}
