package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// Only synthetic fixtures reach these logs. Callers must never pass live data.
func measureRead(t *testing.T, name, command string, raw []byte) {
	t.Helper()
	var b bytes.Buffer
	if err := renderView("compact", command, raw, nil, &b); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(b.Bytes()) || bytes.Contains(b.Bytes(), []byte("sensitive")) {
		t.Fatal("unsafe or malformed projection")
	}
	t.Logf("FOCUS_SAMPLE %s json %s", name, bytes.TrimSpace(raw))
	t.Logf("FOCUS_SAMPLE %s compact %s", name, bytes.TrimSpace(b.Bytes()))
}

func TestFocusedResume(t *testing.T) {
	h := fixtureHub(t)
	var normal, compact bytes.Buffer
	for _, short := range []bool{false, true} {
		var err error
		if short {
			err = resumePreview(h.project, projectAccess{}, "OLD-17", handoffFixture(t), compactResumeWriter{&compact})
		} else {
			err = resumePreview(h.project, projectAccess{}, "OLD-17", handoffFixture(t), &normal)
		}
		if err != nil && err != packExit(7) {
			t.Fatal(err)
		}
	}
	var raw struct {
		ID      string `json:"content_id"`
		Payload []struct{ Authority string }
	}
	var v struct {
		ID    string `json:"content_id"`
		Items [][]any
	}
	if json.Unmarshal(normal.Bytes(), &raw) != nil || json.Unmarshal(compact.Bytes(), &v) != nil || v.ID == "" || raw.ID != v.ID {
		t.Fatal("changed snapshot")
	}
	for _, line := range v.Items {
		if len(line) != 4 || raw.Payload[int(line[0].(float64))].Authority != line[1] {
			t.Fatal(line)
		}
	}
	for _, want := range []string{"Report count pending verification", "reported", "verified", "AC-1", "AC-2", "preview_only"} {
		if !strings.Contains(compact.String(), want) {
			t.Fatal(want)
		}
	}
	if strings.Contains(compact.String(), "canary") {
		t.Fatal("unsafe projection")
	}
	t.Logf("FOCUS_SAMPLE resume json %s", bytes.TrimSpace(normal.Bytes()))
	t.Logf("FOCUS_SAMPLE resume compact %s", bytes.TrimSpace(compact.Bytes()))
}
