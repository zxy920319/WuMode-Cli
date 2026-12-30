package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestResumeIntent(t *testing.T) {
	if _, _, err := briefOptions(strings.Fields("brief --intent resume")); err == nil {
		t.Fatal("unscoped")
	}
	key, intent, err := briefOptions(strings.Fields("brief --intent resume --ticket old-17"))
	if err != nil || key != "OLD-17" || intent != "resume" {
		t.Fatal(key, intent, err)
	}
	for _, failure := range []string{"", "drift", "revoke", "device", "cross"} {
		h := fixtureHub(t)
		h.failure = failure
		h.reply.LatestProgress = "done according to caller"
		var buf bytes.Buffer
		err := resumePreview(h.project, projectAccess{}, key, h.call, compactResumeWriter{&buf})
		if failure != "" {
			if err == nil || strings.Contains(buf.String(), "done according") {
				t.Fatal(failure, err)
			}
			continue
		}
		if !errors.Is(err, packExit(7)) || !json.Valid(buf.Bytes()) {
			t.Fatal(err, buf.String())
		}
		for _, s := range []string{"reported", "done according", "preview_only", "missing", "OLD-17", "--format json"} {
			if !strings.Contains(buf.String(), s) {
				t.Fatal(s, buf.String())
			}
		}
		if h.reads != 2 {
			t.Fatal(h.calls)
		}
	}
}
