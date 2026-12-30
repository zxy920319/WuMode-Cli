package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// Opt-in, single-folder Code workspace. No arbitrary path or settings in the
// operator or model protocol. The verifier always reads the original document.
type workspaceRepair struct{ doctorTarget }
type workspacePin struct{ Path, Profile, Document, Original, Last string }
type folderEdit struct {
	Pin           workspacePin
	Before, After []byte
}

var folderName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_ -]{0,62}$`)

func (d workspaceRepair) root() string { return filepath.Join(d.home, "Workspaces") }
func (d workspaceRepair) path() string { return filepath.Join(d.root(), "WuMode.code-workspace") }
func (d workspaceRepair) pin() string  { return productJoin(d.base, "doctor-host", "workspace.dpapi") }
func digestWorkspace(b []byte) string  { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (d workspaceRepair) document(name string) string {
	if !folderName.MatchString(name) || strings.HasSuffix(name, " ") || !filepath.IsLocal(name) {
		return ""
	}
	path := filepath.Join(d.root(), name, "README.md")
	if !safeProductPath(d.home, path) {
		return ""
	}
	info, err := os.Lstat(path)
	if err != nil || info.Size() == 0 || info.Size() > 1<<20 {
		return ""
	}
	hash, err := fileHash(path)
	if err != nil || len(hash) != 64 {
		return ""
	}
	return hash
}
func (d workspaceRepair) read() ([]byte, string, error) {
	if !filepath.IsAbs(d.home) || !safeProductPath(d.home, d.path()) {
		return nil, "", invalid
	}
	info, err := os.Lstat(d.path())
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return nil, "", invalid
	}
	raw, err := os.ReadFile(d.path())
	var cfg struct {
		Folders []struct {
			Path string `json:"path"`
		} `json:"folders"`
	}
	if err != nil || strictInput(raw, &cfg) != nil || len(cfg.Folders) != 1 {
		return nil, "", invalid
	}
	var compact bytes.Buffer
	canonical, _ := json.Marshal(cfg)
	name := cfg.Folders[0].Path
	if json.Compact(&compact, raw) != nil || !bytes.Equal(compact.Bytes(), canonical) || !folderName.MatchString(name) || !filepath.IsLocal(name) {
		return nil, "", invalid
	}
	return raw, name, nil
}
func (d workspaceRepair) protect(action string, out io.Writer) error {
	if !filepath.IsAbs(d.base) || os.MkdirAll(d.records(), 0700) != nil {
		return invalid
	}
	unlock, err := relocationLock(d.records(), "doctor/resource/workspace.open")
	if err != nil {
		return invalid
	}
	defer unlock()
	if action == "forget" {
		if err = os.Remove(d.pin()); err != nil && !os.IsNotExist(err) {
			return invalid
		}
	} else {
		b, name, err := d.read()
		if err != nil {
			return invalid
		}
		pin := workspacePin{d.path(), digestWorkspace(b), d.document(name), name, ""}
		if pin.Document == "" || saveProtected(d.pin(), pin) != nil {
			return invalid
		}
	}
	return json.NewEncoder(out).Encode(map[string]bool{"protected": action == "protect"})
}
func (d workspaceRepair) probeWorkspace(o *doctorObservation) {
	var pin workspacePin
	if _, err := os.Lstat(d.pin()); os.IsNotExist(err) {
		o.result("UNBOUND", "workspace", "not_applicable", "no_protected_workspace", "Protect a working single-folder workspace first.")
		return
	}
	b, name, err := d.read()
	if readProtected(d.pin(), &pin) != nil || pin.Path != d.path() || err != nil || pin.Document == "" {
		o.result("CUSTOM", "workspace", "blocked", "unsafe_workspace", "Check the local workspace registration.")
		return
	}
	if d.document(name) == pin.Document {
		o.result("OPENED", "workspace", "ready", "document_verified", "")
		return
	}
	if digestWorkspace(b) != pin.Profile && digestWorkspace(b) != pin.Last {
		o.result("CUSTOM", "workspace", "blocked", "workspace_changed", "Review local changes.")
		return
	}
	if _, err = os.Lstat(filepath.Join(d.root(), name)); !os.IsNotExist(err) {
		o.result("CHANGED", "workspace", "blocked", "document_changed", "Confirm the original document.")
		return
	}
	o.result("UNRESOLVED", "workspace", "failed", "missing_folder", "Use the authorized repair agent or restore the original folder.")
}

func (d workspaceRepair) inspect(pin workspacePin) (names, states []string) {
	entries, err := os.ReadDir(d.root())
	if err != nil || len(entries) > 128 {
		return nil, nil
	}
	for _, f := range entries {
		if !f.IsDir() || !folderName.MatchString(f.Name()) {
			continue
		}
		if len(names) == 16 {
			return nil, nil
		}
		state := "different_document"
		switch d.document(f.Name()) {
		case "":
			state = "missing"
		case pin.Document:
			state = "same_document"
		}
		names = append(names, f.Name())
		states = append(states, state)
	}
	return
}

// The only known recipe is returning to the originally protected location.
// An unknown move requires an agent to discover the new destination.
func (d workspaceRepair) Plan(doctorObservation) (repairPlan, error) {
	var pin workspacePin
	raw, old, err := d.read()
	if err != nil || readProtected(d.pin(), &pin) != nil || pin.Last != digestWorkspace(raw) || d.document(pin.Original) != pin.Document {
		return repairPlan{}, invalid
	}
	return folderPlan(pin, raw, old, pin.Original, nil), nil
}
func folderPlan(pin workspacePin, raw []byte, old, name string, grant *agentBinding) repairPlan {
	pos := bytes.LastIndex(raw, []byte(`"`+old+`"`))
	if pos < 0 {
		return repairPlan{}
	}
	after := append(bytes.Clone(raw[:pos]), []byte(`"`+name+`"`)...)
	after = append(after, raw[pos+len(old)+2:]...)
	snap, _ := json.Marshal(folderEdit{pin, raw, after})
	return repairPlan{Resource: "workspace.open", Before: digestWorkspace(raw), Expected: digestWorkspace(after), Snapshot: snap, Grant: grant}
}
func (d workspaceRepair) remember(p repairPlan) error {
	var s folderEdit
	if !d.Allowed(p) || json.Unmarshal(p.Snapshot, &s) != nil {
		return invalid
	}
	s.Pin.Last = p.Expected
	return saveProtected(d.pin(), s.Pin)
}
func (d workspaceRepair) Version(p repairPlan) (string, error) { return fileHash(d.path()) }
func (d workspaceRepair) Allowed(p repairPlan) bool {
	var s folderEdit
	var pin workspacePin
	return json.Unmarshal(p.Snapshot, &s) == nil && readProtected(d.pin(), &pin) == nil && pin == s.Pin && pin.Path == d.path() && safeProductPath(d.home, d.path())
}
func (d workspaceRepair) Apply(p repairPlan, _ uuid.UUID) error { return d.write(p, false) }
func (d workspaceRepair) Restore(p repairPlan) error            { return d.write(p, true) }
func (d workspaceRepair) write(p repairPlan, restore bool) error {
	var s folderEdit
	if json.Unmarshal(p.Snapshot, &s) != nil || !d.Allowed(p) {
		return invalid
	}
	before, after := s.Before, s.After
	if restore {
		before, after = after, before
	}
	f, err := os.CreateTemp(d.root(), ".workspace-*")
	if err != nil {
		return invalid
	}
	defer os.Remove(f.Name())
	_, err = f.Write(after)
	if f.Close() != nil || err != nil {
		return invalid
	}
	b, _, err := d.read()
	if err != nil || !bytes.Equal(b, before) {
		return invalid
	}
	return os.Rename(f.Name(), d.path())
}
