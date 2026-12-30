package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Bind recovery to the exact working installation. No downloads, PATH
// changes, arbitrary hook commands or user-supplied executable targets.
type hostRepair struct {
	doctorTarget
	op string
}
type hostPin struct {
	Path, Digest, Binary string
	Entry                []byte
}

func (d hostRepair) pinFile() string { return productJoin(d.base, "doctor-host", d.op+".dpapi") }
func (d hostRepair) path() string {
	if d.op == "cli" {
		return filepath.Join(d.home, ".local", "bin", "wumode.exe")
	}
	return filepath.Join(d.home, ".cursor", "hooks.json")
}
func fileHash(path string) (string, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "absent", nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 128<<20 || unsafeBindingPath(path) {
		return "", invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
func readProtected(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	b, err := protect(raw, true)
	if err != nil {
		return err
	}
	defer clear(b)
	return json.Unmarshal(b, dst)
}
func (d hostRepair) loadPin() (hostPin, error) {
	var pin hostPin
	if readProtected(d.pinFile(), &pin) != nil || pin.Path != d.path() || !safeProductPath(d.home, pin.Path) || len(pin.Digest) != 64 {
		return pin, invalid
	}
	exe, err := os.Executable()
	if err != nil {
		return pin, invalid
	}
	hash, err := fileHash(exe)
	if err != nil || hash != pin.Binary {
		return pin, invalid
	}
	return pin, nil
}
func (d hostRepair) protectHost(action string, out io.Writer) error {
	if !filepath.IsAbs(d.home) || !filepath.IsAbs(d.base) || (d.op != "cli" && d.op != "hook") {
		return invalid
	}
	if err := os.MkdirAll(d.records(), 0700); err != nil {
		return invalid
	}
	release, err := relocationLock(d.records(), "doctor/resource/"+d.op)
	if err != nil {
		return invalid
	}
	defer release()
	if action == "forget" {
		if err = os.Remove(d.pinFile()); err != nil && !os.IsNotExist(err) {
			return invalid
		}
		return json.NewEncoder(out).Encode(map[string]bool{"protected": false})
	}
	exe, err := os.Executable()
	if err != nil || !safeProductPath(d.home, d.path()) {
		return invalid
	}
	hash, err := fileHash(exe)
	if err != nil {
		return invalid
	}
	pin := hostPin{Path: d.path(), Binary: hash}
	pin.Digest, err = fileHash(pin.Path)
	if err != nil || pin.Digest == "absent" {
		return invalid
	}
	if d.op == "cli" {
		if !strings.EqualFold(exe, pin.Path) || d.probe("cli").State != "ready" || pin.Digest != hash {
			return invalid
		}
	} else {
		// Only an isolated, unmodified WuMode registration is eligible. A
		// customized file or any other hook is never copied into the journal.
		if currentIdentity(d.native).Agent != "cursor" || strings.ContainsAny(exe, "\"\r\n&|<>%`$!^") {
			return invalid
		}
		var cfg struct {
			Version int
			Hooks   struct {
				SessionStart []struct{ Type, Command string }
			}
		}
		raw, err := os.ReadFile(pin.Path)
		if err != nil || len(raw) > 4096 {
			return invalid
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if !json.Valid(raw) || dec.Decode(&cfg) != nil || cfg.Version != 1 || len(cfg.Hooks.SessionStart) != 1 {
			return invalid
		}
		cmd := cfg.Hooks.SessionStart[0]
		if cmd.Type != "command" || cmd.Command != "\""+filepath.ToSlash(exe)+"\" hook session-start --harness cursor" {
			return invalid
		}
		canonical, _ := json.Marshal(map[string]any{"version": 1, "hooks": map[string]any{"sessionStart": []any{map[string]string{"type": "command", "command": cmd.Command}}}})
		pin.Entry = canonical
		pin.Digest = fmt.Sprintf("%x", sha256.Sum256(canonical))
	}
	if err = saveProtected(d.pinFile(), pin); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(map[string]any{"protected": true, "operation": d.op})
}
func (d hostRepair) Plan(o doctorObservation) (repairPlan, error) {
	pin, err := d.loadPin()
	if err != nil {
		return repairPlan{}, invalid
	}
	if d.op == "cli" {
		if _, err := exec.LookPath("wumode.exe"); err == nil {
			return repairPlan{}, modified
		}
	} else if currentIdentity(d.native).Agent != "cursor" && (o.Operation != "cursor.hook" || o.Code != "HOOK_MISSING") {
		return repairPlan{}, invalid
	}
	return repairPlan{Resource: d.op, Before: "absent", Expected: pin.Digest}, nil
}
func (d hostRepair) Version(p repairPlan) (string, error) { return fileHash(d.path()) }
func (d hostRepair) Allowed(p repairPlan) bool {
	pin, err := d.loadPin()
	return err == nil && p.Resource == d.op && pin.Digest == p.Expected
}
func publishExclusive(root *os.Root, path string, data []byte) error {
	staged := path + "." + uuid.NewString()
	f, err := root.OpenFile(staged, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(staged)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil {
		return invalid
	}
	return root.Link(staged, path)
}
func (d hostRepair) Apply(p repairPlan, key uuid.UUID) error {
	pin, err := d.loadPin()
	if err != nil || pin.Digest != p.Expected {
		return invalid
	}
	if d.op == "hook" {
		root, err := os.OpenRoot(filepath.Dir(pin.Path))
		if err != nil {
			return invalid
		}
		defer root.Close()
		return publishExclusive(root, filepath.Base(pin.Path), pin.Entry)
	}
	exe, err := os.Executable()
	if err != nil {
		return invalid
	}
	if err = os.Link(exe, pin.Path); err != nil {
		return err
	}
	if !d.verifyCLI() {
		return invalid
	}
	return nil
}
func (d hostRepair) verifyCLI() bool {
	pin, err := d.loadPin()
	if err != nil {
		return false
	}
	path, err := exec.LookPath("wumode.exe")
	if err != nil || !strings.EqualFold(path, pin.Path) {
		return false
	}
	hash, err := fileHash(path)
	if err != nil || hash != pin.Digest {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, path, "--version").Output()
	return err == nil && strings.TrimSpace(string(b)) == clientVersion()
}
func (d hostRepair) Restore(p repairPlan) error {
	if !d.Allowed(p) {
		return invalid
	}
	path := d.path()
	v, err := fileHash(path)
	if err != nil || v != p.Expected {
		return modified
	}
	temp := path + ".rollback-" + uuid.NewString()
	if err = os.Rename(path, temp); err != nil {
		return err
	}
	if check, err := fileHash(temp); err != nil || check != p.Expected {
		_ = os.Link(temp, path)
		return modified
	}
	return os.Remove(temp)
}

type hookReceipt struct {
	Digest string
	At     int64
}

func recordCursorEvent(base string) {
	home, err := os.UserHomeDir()
	if err != nil || base == "" {
		return
	}
	d := hostRepair{doctorTarget{base: base, home: home}, "hook"}
	pin, err := d.loadPin()
	if err != nil {
		return
	}
	digest, err := fileHash(pin.Path)
	if err != nil || digest != pin.Digest {
		return
	}
	_ = saveProtected(d.pinFile()+".receipt", hookReceipt{digest, time.Now().UnixNano()})
}
func (t doctorTarget) protectedHook(o *doctorObservation) bool {
	d := hostRepair{t, "hook"}
	pin, err := d.loadPin()
	if err != nil {
		return false
	}
	h, err := fileHash(pin.Path)
	if err != nil {
		return false
	}
	if h == "absent" {
		o.result("HOOK_MISSING", "client", "failed", "protected_hook_missing", "Restore the protected registration and wait for a fresh host receipt.")
		return true
	}
	var receipt hookReceipt
	info, err := os.Stat(pin.Path)
	if err == nil && h == pin.Digest && readProtected(d.pinFile()+".receipt", &receipt) == nil && receipt.Digest == h && receipt.At >= info.ModTime().UnixNano() && time.Since(time.Unix(0, receipt.At)) >= 0 && time.Since(time.Unix(0, receipt.At)) < 24*time.Hour {
		o.result("HOOK_WORKING", "cursor.sessionStart", "ready", "fresh_event_receipt", "Continue in Cursor.")
		return true
	}
	return false
}
