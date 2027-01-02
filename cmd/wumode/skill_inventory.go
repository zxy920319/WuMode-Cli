package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

//go:embed skill_history.json
var skillHistory []byte
var recognizedSkills = func() map[string][]string {
	var m map[string][]string
	if err := json.Unmarshal(skillHistory, &m); err != nil {
		panic(err)
	}
	return m
}()

func skillDigest(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))))
}
func sameSkill(data []byte, content string) bool {
	return skillDigest(data) == skillDigest([]byte(content))
}
func historicFile(name, file string, data []byte) bool {
	return slices.Contains(recognizedSkills[name+"/"+file], skillDigest(data))
}
func classifySkill(name, file string, data []byte, content string) string {
	if content != "" && sameSkill(data, content) {
		return "current"
	}
	if previousSkillFile(name, file, data) {
		return "previous"
	}
	if len(bytes.TrimSpace(data)) == 0 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "damaged"
	}
	if file == skillFile {
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		header, _, ok := strings.Cut(text, "\n---\n")
		if !ok || !strings.HasPrefix(header, "---\n") {
			return "custom"
		}
		if !strings.Contains("\n"+header+"\n", "\nname: "+name+"\n") {
			return "incompatible"
		}
	}
	return "custom"
}

type skillRecord struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Bundled   string `json:"bundled_sha256,omitempty"`
	Installed string `json:"installed_sha256,omitempty"`
}
type skillReport struct {
	Version int           `json:"manifest_version"`
	Current bool          `json:"current"`
	Files   []skillRecord `json:"files"`
}

func inspectSkills(home, name string) (skillReport, error) {
	r := skillReport{Version: 1, Current: true, Files: []skillRecord{}}
	add := func(n, file, content string) error {
		status, digest, err := inspectFile(home, n, file, content)
		if err != nil {
			return err
		}
		f := skillRecord{Path: n + "/" + file, Status: status, Installed: digest}
		if content != "" {
			f.Bundled = skillDigest([]byte(content))
		}
		if status != "current" {
			r.Current = false
		}
		r.Files = append(r.Files, f)
		return nil
	}
	if name == "" || name == "wumode" {
		if err := add("wumode", skillFile, skillCurrent); err != nil {
			return r, err
		}
	}
	dirs, err := modules.ReadDir("skills")
	if err != nil {
		return r, err
	}
	for _, d := range dirs {
		if name != "" && name != d.Name() {
			continue
		}
		files, err := skillFiles(d.Name())
		if err != nil {
			return r, err
		}
		for _, file := range files {
			data, err := modules.ReadFile("skills/" + d.Name() + "/" + file)
			if err != nil {
				return r, err
			}
			if err = add(d.Name(), file, string(data)); err != nil {
				return r, err
			}
		}
	}
	if len(r.Files) == 0 {
		return r, invalid
	}
	if name == "" || name == "wumode-deck" {
		const legacy = "wumode-desktop"
		state, _, err := inspectFile(home, legacy, skillFile, "")
		if err != nil {
			return r, err
		}
		if state != "missing" {
			for _, file := range []string{skillFile, "guide.md"} {
				if err = add(legacy, file, ""); err != nil {
					return r, err
				}
			}
		}
	}
	return r, nil
}

func skillCommand(home string, args []string, w io.Writer) error {
	if len(args) == 0 {
		return invalid
	}
	action, args := args[0], args[1:]
	full := action == "status" && len(args) > 0 && args[0] == "--full"
	if full {
		args = args[1:]
	}
	if action == "sync" && len(args) > 0 && args[0] == "--check" {
		action = "diff"
		args = args[1:]
	}
	if len(args) > 1 || len(args) == 1 && args[0] == "" {
		return invalid
	}
	name := ""
	if len(args) == 1 {
		name = args[0]
	}
	if name == "wumode-desktop" {
		return invalid
	}
	switch action {
	case "status", "diff", "verify":
		report, err := inspectSkills(home, name)
		if err != nil {
			return err
		}
		if action == "status" && !full {
			issues := []skillRecord{}
			for _, f := range report.Files {
				if f.Status != "current" {
					issues = append(issues, skillRecord{Path: f.Path, Status: f.Status})
				}
			}
			return json.NewEncoder(w).Encode(summaryFields{"manifest_version": report.Version, "current": report.Current, "checked": len(report.Files), "files": issues, "details": "skill status --full"})
		}
		if action == "diff" {
			report.Files = slices.DeleteFunc(report.Files, func(f skillRecord) bool { return f.Status == "current" })
		}
		if err = json.NewEncoder(w).Encode(report); err != nil {
			return err
		}
		if action == "verify" && !report.Current {
			return fmt.Errorf("skill inventory differs from this build")
		}
		return nil
	default:
		if err := manageSelection(home, action, name, w); err != nil {
			return err
		}
		if action == "sync" {
			report, err := inspectSkills(home, name)
			if err != nil {
				return err
			}
			if !report.Current {
				return modified
			}
		}
		return nil
	}
}
