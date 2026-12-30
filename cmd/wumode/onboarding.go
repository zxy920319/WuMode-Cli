package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// Bind the preview to local identities, without persisting any project content.
func setupIdentity(root *os.Root, expected string) (string, string, error) {
	var project, slug string
	digest := sha256.New()
	for _, dir := range []string{".wumode", ".witchup"} {
		info, err := root.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", "", invalid
		}
		for _, file := range []string{"config.json", "project.yaml"} {
			if dir == ".witchup" && file == "config.json" {
				continue
			}
			path := filepath.Join(dir, file)
			st, err := root.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || !st.Mode().IsRegular() || st.Size() > projectConfigLimit {
				return "", "", invalid
			}
			raw, err := root.ReadFile(path)
			if err != nil {
				return "", "", invalid
			}
			fmt.Fprintf(digest, "%s:%x\n", path, sha256.Sum256(raw))
			var id, alias string
			if file == "config.json" {
				c, e := parseProjectConfig(raw)
				if e != nil {
					return "", "", invalid
				}
				id, alias = c.ProjectID, c.Slug
			} else {
				c, e := scanProjectYAML(bufio.NewScanner(bytes.NewReader(raw)))
				if e != nil {
					return "", "", invalid
				}
				if c.ID != uuid.Nil {
					id = c.ID.String()
				}
				alias = c.Slug
			}
			if id != "" && project != "" && id != project || alias != "" && slug != "" && alias != slug && (id == "" || project == "") {
				return "", "", fmt.Errorf("checkout identities disagree, verify the project before setup")
			}
			if id != "" {
				project = id
			}
			if alias != "" {
				slug = alias
			}
		}
	}
	if expected != "" && project != expected {
		return "", "", fmt.Errorf("expected project differs or is unbound, verify with wumode init --list")
	}
	return project, fmt.Sprintf("%x", digest.Sum(nil)), nil
}

// Keep source text local. Match fixed signals only, never copy a repository
// line or execute a command taken from untrusted files.
func setupSuggestions(root *os.Root, out io.Writer) error {
	hints := []map[string]string{}
	for _, s := range []struct{ path, signal, part, text string }{
		{"README.md", "go test ./...", "verification", "Confirm whether go test ./... is the project check."},
		{"README.md", "npm test", "verification", "Confirm whether npm test is the project check."},
		{"AGENTS.md", "pull request", "review", "Confirm when pull request review is required."},
		{"CONTRIBUTING.md", "pull request", "review", "Confirm the contribution review process."},
		{"test.py", "unittest", "verification", "Confirm the Python unittest entry point."},
		{"main_test.go", "func Test", "verification", "Confirm the Go test scope."},
	} {
		info, err := root.Lstat(s.path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return invalid
		}
		raw, e := root.ReadFile(s.path)
		if e != nil {
			return invalid
		}
		text := string(raw)
		if s.path == "AGENTS.md" {
			if _, e := managedContent(raw, workflowHint); e != nil {
				return e
			}
			if start, end := strings.Index(text, instructionStart), strings.Index(text, instructionEnd); start >= 0 && end > start {
				text = text[:start] + "\n" + text[end+len(instructionEnd):]
			}
		}
		if strings.Contains(strings.ToLower(text), strings.ToLower(s.signal)) {
			hints = append(hints, map[string]string{"source": s.path, "field": s.part, "suggestion": s.text})
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"suggestions": hints, "next": "Review the sources locally. Transfer only chosen suggestions to the Hub Instructions draft. Publication requires confirmation."})
}
