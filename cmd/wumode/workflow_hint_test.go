package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSetupPreservesOwnerContent(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, template := range []bool{false, true} {
		args := []string{}
		if template {
			args = append(args, "--pr-template")
		}
		plan := func() (string, string, bool) {
			t.Helper()
			var b bytes.Buffer
			if e := workflowHintCommand(dir, append(args, "--plan"), &b); e != nil {
				t.Fatal(e)
			}
			var v struct {
				Plan, File string
				Changed    bool
			}
			if e := json.Unmarshal(b.Bytes(), &v); e != nil {
				t.Fatal(e)
			}
			return v.Plan, filepath.Join(dir, v.File), v.Changed
		}
		digest, path, _ := plan()
		if _, e := os.Stat(path); !os.IsNotExist(e) {
			t.Fatal("plan wrote files")
		}
		if e := workflowHintCommand(dir, append(args, "--apply", digest), io.Discard); e != nil {
			t.Fatal(e)
		}
		if _, _, changed := plan(); changed {
			t.Fatal("not idempotent")
		}
		initial := []byte("owner\r\n")
		if e := os.WriteFile(path, initial, 0600); e != nil {
			t.Fatal(e)
		}
		if e := workflowHintCommand(dir, append(args, "--apply", digest), io.Discard); e == nil {
			t.Fatal("stale plan applied")
		}
		digest, _, _ = plan()
		if e := workflowHintCommand(dir, append(args, "--apply", digest), io.Discard); e != nil {
			t.Fatal(e)
		}
		data, _ := os.ReadFile(path)
		if !bytes.HasPrefix(data, initial) || bytes.Contains(bytes.ReplaceAll(data, []byte("\r\n"), nil), []byte("\n")) {
			t.Fatal("lost formatting")
		}
	}
	if _, err := managedContent([]byte(instructionStart), workflowHint); err == nil {
		t.Fatal("unpaired marker")
	}
}
