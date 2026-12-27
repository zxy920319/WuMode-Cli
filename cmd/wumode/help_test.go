package main

import (
	"strings"
	"testing"
)

func TestCompileContextHelpWithoutProfile(t *testing.T) {
	for _, args := range [][]string{
		{"compile-context", "--help"},
		{"--project", "00000000-0000-0000-0000-000000000001", "compile-context", "--help"},
	} {
		var out strings.Builder
		if err := run(args, "", "", nil, &out); err != nil {
			t.Fatal(err)
		}
		for _, required := range []string{"ticket_key", "full", "preview", "pointer", "ack", "citations", "source_changed", "history"} {
			if !strings.Contains(out.String(), required) {
				t.Errorf("compile-context help missing %q", required)
			}
		}
	}
}
