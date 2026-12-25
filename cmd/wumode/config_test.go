package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingJoinPrefersWuModeThenLegacy(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "Witchup", "codex-device.dpapi")
	if err := os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := existingJoin(dir, "codex-device.dpapi"); got != legacy {
		t.Fatal(got)
	}
	current := filepath.Join(dir, "WuMode", "codex-device.dpapi")
	if err := os.MkdirAll(filepath.Dir(current), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(current, []byte("current"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := existingJoin(dir, "codex-device.dpapi"); got != current {
		t.Fatal(got)
	}
	if got := existingJoin(dir, "missing.dpapi"); got != filepath.Join(dir, "WuMode", "missing.dpapi") {
		t.Fatal(got)
	}
}

func TestWriteJoinAlwaysWuMode(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "Witchup", "codex-device.dpapi")
	if err := os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := existingJoin(dir, "codex-device.dpapi"); got != legacy {
		t.Fatal(got)
	}
	if got := writeJoin(dir, "codex-device.dpapi"); got != filepath.Join(dir, "WuMode", "codex-device.dpapi") {
		t.Fatal(got)
	}
}
