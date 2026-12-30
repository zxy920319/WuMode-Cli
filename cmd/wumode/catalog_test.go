package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestOfflineCatalog(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, cmd := range []string{"--help", "help", "--version", "help context", "--project not-a-profile status --help", "commands --json", "--session offline commands --help"} {
		var buf strings.Builder
		if err := run(strings.Fields(cmd), "", "", nil, &buf); err != nil || buf.Len() == 0 {
			t.Fatal(cmd, err)
		}
		if cmd == "commands --json" {
			var catalog []commandHelp
			if err := json.Unmarshal([]byte(buf.String()), &catalog); err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, c := range catalog {
				if seen[c.Name] || c.Summary == "" {
					t.Fatal(c)
				}
				seen[c.Name] = true
				var help strings.Builder
				if err := run([]string{"help", c.Name}, "", "", nil, &help); err != nil || !strings.Contains(help.String(), c.Name) {
					t.Fatal(c.Name, err)
				}
			}
			for _, name := range strings.Fields("status context history overview manage next capabilities connect setup execution start prepare complete resume ticket-hook desktop business review memory files sync") {
				if !seen[name] {
					t.Fatal(name)
				}
			}
			if seen["context-facts"] || seen["resume-check"] || seen["assistant/v1/take"] {
				t.Fatal("internal routes exposed")
			}
		}
	}
	for _, args := range [][]string{{"help", "missing"}, {"missing"}} {
		if err := run(args, "", "", nil, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "--help") {
			t.Fatal(err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}
