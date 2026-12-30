package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestDoctorSkillUpgrade(t *testing.T) {
	prior, e := os.ReadFile("testdata/prior-skill.md")
	if e != nil {
		t.Fatal(e)
	}
	home, base := t.TempDir(), t.TempDir()
	target := doctorTarget{base: base, dir: base, home: home, native: uuid.NewString()}
	d := skillInstall{home}
	if err := manageSelection(home, "sync", "", io.Discard); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".agents", "skills", "wumode", skillFile)
	if err := os.WriteFile(path, prior, 0600); err != nil {
		t.Fatal(err)
	}
	plan, err := d.Plan(target.probe("skills"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Apply(plan, uuid.New()) != nil || target.probe("skills").State != "ready" {
		t.Fatal("upgrade")
	}
	if d.Restore(plan) != nil {
		t.Fatal("rollback")
	}
	if data, _ := os.ReadFile(path); string(data) != string(prior) {
		t.Fatal("lost previous")
	}
	var b bytes.Buffer
	if err := target.runCommand([]string{"repair", "--for", "skills"}, &b); err != nil {
		t.Fatal(err)
	}
	var result repairRun
	if json.Unmarshal(b.Bytes(), &result) != nil || result.State != "complete" {
		t.Fatal("not verified")
	}
	if err := os.WriteFile(path, []byte("custom"), 0600); err != nil {
		t.Fatal(err)
	}
	if d.Restore(plan) == nil {
		t.Fatal("overwrote concurrent edit")
	}
	if err := target.runCommand([]string{"repair", "--for", "skills"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "custom" {
		t.Fatal("custom lost")
	}
}
func TestDoctorCursorReceipt(t *testing.T) {
	home, base := t.TempDir(), t.TempDir()
	t.Setenv("USERPROFILE", home)
	exe, _ := os.Executable()
	dir := filepath.Join(home, ".cursor")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hooks.json")
	command := "\"" + filepath.ToSlash(exe) + "\" hook session-start --harness cursor"
	data, _ := json.Marshal(map[string]any{"version": 1, "hooks": map[string]any{"sessionStart": []any{map[string]string{"type": "command", "command": command}}}})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) repairRun {
		t.Helper()
		var b bytes.Buffer
		if err := run(append([]string{"--session", "cursor:fixture", "doctor"}, args...), base, "", nil, &b); err != nil {
			t.Fatal(err)
		}
		var r repairRun
		if json.Unmarshal(b.Bytes(), &r) != nil {
			t.Fatal("invalid")
		}
		return r
	}
	call("protect", "--for", "hook")
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	r := call("repair", "--for", "hook")
	if r.Unverified != 1 || r.Items[0].State != "awaiting_event" {
		t.Fatal(r)
	}
	actual, _ := os.ReadFile(path)
	if !bytes.Equal(data, actual) {
		t.Fatal("unexpected command")
	}
	payload, _ := json.Marshal(map[string]any{"hook_event_name": "sessionStart", "conversation_id": "fixture", "cwd": home})
	var b bytes.Buffer
	if err := run([]string{"hook", "session-start", "--harness", "cursor"}, base, "", bytes.NewReader(payload), &b); err != nil || !bytes.Contains(b.Bytes(), []byte("additional_context")) {
		t.Fatal("no hook response")
	}
	if updated := call("resume", r.ID.String()); updated.State != "complete" {
		t.Fatal(updated)
	}
	if err := os.Rename(path, path+".again"); err != nil {
		t.Fatal(err)
	}
	project, device, id := uuid.NewString(), uuid.NewString(), uuid.NewString()
	viaDeck := func(args ...string) repairRun {
		var buf bytes.Buffer
		if err := run(append([]string{"--session", "wumode-doctor", "--device", device, "--project", project, "doctor"}, args...), base, "", nil, &buf); err != nil {
			t.Fatal(err)
		}
		var result repairRun
		if json.Unmarshal(buf.Bytes(), &result) != nil || result.ID.String() != id {
			t.Fatal("scope")
		}
		return result
	}
	request := []string{"repair", "--for", "cursor.hook", "--run-id", id}
	first := viaDeck(request...)
	if first.Unverified != 1 || viaDeck(request...).Items[0].Key != first.Items[0].Key {
		t.Fatal(first)
	}
	recordCursorEvent(base)
	if viaDeck("resume", id).State != "complete" || viaDeck("status", id).Items[0].State != "verified" {
		t.Fatal("missing verification")
	}
	call("forget", "--for", "hook")
	if err := os.Rename(path, path+".removed"); err != nil {
		t.Fatal(err)
	}
	if call("repair", "--for", "hook").Items[0].State == "verified" {
		t.Fatal("restored after revoke")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("wrote after revoke")
	}
}

func TestDoctorStandaloneDeck(t *testing.T) {
	for _, mode := range []string{"ok", "denied", "lost"} {
		t.Run(mode, func(t *testing.T) {
			target := doctorTarget{base: t.TempDir()}
			if os.MkdirAll(target.records(), 0700) != nil {
				t.Fatal("directory")
			}
			j := repairJournal{Run: repairRun{ID: uuid.New()}}
			item := repairItem{Before: &doctorObservation{Installed: "0.1.75"}}
			attempts := 0
			err := target.engine().restoreEndpoint(&j, &item, func(version string) (deckReply, error) {
				attempts++
				if version != "0.1.75" {
					t.Fatal("version changed")
				}
				if mode == "denied" {
					return deckReply{}, deckFailure("denied")
				}
				if mode == "lost" && attempts == 2 {
					return deckReply{}, deckUnavailable
				}
				return deckReply{Code: "ok", Epoch: uint64(attempts), State: "ready", Actions: []string{"capabilities"}}, nil
			})
			if err != nil || item.State != map[string]string{"ok": "verified", "denied": "authorization_required", "lost": "unverified"}[mode] || mode == "denied" && attempts != 1 {
				t.Fatal(err, item, attempts)
			}
		})
	}
}
