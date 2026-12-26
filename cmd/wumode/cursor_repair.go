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
)

var legacyCursor = regexp.MustCompile(`(?i)^powershell(?:\.exe)? -NoProfile -ExecutionPolicy Bypass -File "[^"]+[/\\]scripts[/\\]cursor-session-start-hook\.ps1" -CliPath "[^"]+[/\\]wumode\.exe"$`)

// A plan is bound to the exact input file and CLI path. Preserve all bytes
// outside the one known JSON string, including other hooks and CRLF.
func migrateCursor(raw []byte, exe string) ([]byte, error) {
	if strings.ContainsAny(exe, "\"\r\n&|<>%`$!^") || !filepath.IsAbs(exe) {
		return nil, invalid
	}
	var config struct {
		Version int
		Hooks   struct {
			SessionStart []struct{ Type, Command string }
		}
	}
	if json.Unmarshal(raw, &config) != nil || config.Version != 1 {
		return nil, invalid
	}
	var old string
	command := "\"" + filepath.ToSlash(exe) + "\" hook session-start --harness cursor"
	for _, entry := range config.Hooks.SessionStart {
		if entry.Type != "command" {
			continue
		}
		if legacyCursor.MatchString(entry.Command) || strings.Contains(entry.Command, "hook session-start --harness cursor") {
			if old != "" {
				return nil, fmt.Errorf("conflicting Cursor hooks; inspect manually")
			}
			old = entry.Command
		}
	}
	if old == command {
		return raw, nil
	}
	if !legacyCursor.MatchString(old) {
		return nil, fmt.Errorf("no known legacy Cursor hook to migrate")
	}
	before, _ := json.Marshal(old)
	after, _ := json.Marshal(command)
	if bytes.Count(raw, before) != 1 {
		return nil, fmt.Errorf("ambiguous Cursor configuration")
	}
	return bytes.Replace(raw, before, after, 1), nil
}

func repairCursor(args []string, out io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return repairCursorAt(filepath.Join(home, ".cursor"), exe, args, out)
}

func repairCursorAt(dir, exe string, args []string, out io.Writer) error {
	if !(len(args) == 1 && args[0] == "--plan" || len(args) == 2 && (args[0] == "--apply" || args[0] == "--rollback")) {
		return invalid
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return invalid
	}
	path := filepath.Join(dir, "hooks.json")
	read := func(p string) ([]byte, error) {
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return nil, invalid
		}
		return os.ReadFile(p)
	}
	current, err := read(path)
	if err != nil {
		return err
	}
	original := current
	backup := path + ".wumode-backup"
	if args[0] == "--rollback" {
		original, err = read(backup)
		if err != nil {
			return err
		}
	}
	result, err := migrateCursor(original, exe)
	if err != nil {
		return err
	}
	hash := sha256.New()
	hash.Write(original)
	hash.Write(result)
	plan := fmt.Sprintf("%x", hash.Sum(nil))
	if len(args) == 2 && args[1] != plan {
		return fmt.Errorf("configuration changed; preview again")
	}
	if args[0] == "--rollback" {
		if !bytes.Equal(current, result) {
			return fmt.Errorf("configuration changed; restore manually")
		}
		result = original
	}
	changed := !bytes.Equal(current, result)
	if len(args) == 2 && changed {
		if args[0] == "--apply" {
			f, e := os.OpenFile(backup, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e == nil {
				_, e = f.Write(original)
				closeErr := f.Close()
				if e != nil {
					return e
				}
				if closeErr != nil {
					return closeErr
				}
			} else if saved, e := read(backup); e != nil || !bytes.Equal(saved, original) {
				return fmt.Errorf("backup already exists; inspect manually")
			}
		}
		tmp, e := os.CreateTemp(dir, ".wumode-*.tmp")
		if e != nil {
			return e
		}
		defer os.Remove(tmp.Name())
		_, e = tmp.Write(result)
		if e == nil {
			e = tmp.Sync()
		}
		closeErr := tmp.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		if now, e := read(path); e != nil || !bytes.Equal(now, current) {
			return fmt.Errorf("configuration changed; preview again")
		}
		if e = os.Rename(tmp.Name(), path); e != nil {
			return e
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"plan": plan, "changed": changed, "mode": args[0], "target": "hooks.sessionStart", "cli": exe})
}
