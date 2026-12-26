package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCursorMigration(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "wumode.exe")
	p := filepath.Join(dir, "hooks.json")
	old := []byte(`{"version":1,"hooks":{"sessionStart":[{"type":"command","command":"powershell -NoProfile -ExecutionPolicy Bypass -File \"D:/old/scripts/cursor-session-start-hook.ps1\" -CliPath \"C:/tools/wumode.exe\""},{"type":"command","command":"keep me"}]}}`)
	if err := os.WriteFile(p, old, 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := repairCursorAt(dir, exe, []string{"--plan"}, &out); err != nil {
		t.Fatal(err)
	}
	var plan struct{ Plan string }
	if json.Unmarshal(out.Bytes(), &plan) != nil || plan.Plan == "" {
		t.Fatal(out.String())
	}
	if err := repairCursorAt(dir, exe, []string{"--apply", "stale"}, io.Discard); err == nil {
		t.Fatal("stale plan applied")
	}
	if err := repairCursorAt(dir, exe, []string{"--apply", plan.Plan}, io.Discard); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	again, err := migrateCursor(got, exe)
	if err != nil || !bytes.Equal(again, got) || !bytes.Contains(got, []byte("keep me")) || !bytes.Contains(got, []byte("--harness cursor")) {
		t.Fatal(err, string(got))
	}
	if err := repairCursorAt(dir, exe, []string{"--rollback", plan.Plan}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if restored, _ := os.ReadFile(p); !bytes.Equal(restored, old) {
		t.Fatal("rollback")
	}
}
