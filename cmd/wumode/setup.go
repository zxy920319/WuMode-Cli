package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/core/repository"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type projectSetup struct {
	ID         uuid.UUID
	Name, Goal string
	Repository struct {
		URL  string `json:"canonical_url"`
		ID   int64
		Name string
	}
	Principles []struct {
		Title    string
		Revision int64
		Doc      uuid.UUID `json:"document_id"`
		Source   uuid.UUID `json:"source_project"`
	}
}
type setupResult struct {
	Files                       map[string]string
	Git, Remote, Target, Branch string
	RepositoryID                int64
}

// Optional legacy scaffolding is deliberately generic. Project goals and
// source titles may contain restricted material, even in a private checkout.
func templates(_ projectSetup) map[string]string {
	return map[string]string{
		"PROJECT.md":        "# Project\n\nRead README.md and CONTRIBUTING.md for local setup and tests. Verify the current goal and published instructions in the authorized WuMode project before delivery. Use a work branch and a pull request.\n",
		"CHARTER.md":        "# Charter\n\nCheck adopted sources and versions in WuMode overview. Offline copies do not grant permission.\n",
		"docs/CHANGELOG.md": "# Change Log\n\nExport merged deliveries from the project in WuMode.\n",
	}
}

func runTool(dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1")
	data, err := cmd.Output()
	if err != nil {
		return "", errors.New("operation unconfirmed")
	}
	return strings.TrimSpace(string(data)), nil
}

type tool func(string, string, ...string) (string, error)

// A deterministic private target and project marker permit reconciliation even
// when the response is lost. No ambiguous failure triggers a second POST.
func ensureRemote(root, state, legacyState, target string, p projectSetup, invoke tool) (string, int64) {
	if p.Repository.ID != 0 {
		return "bound", p.Repository.ID
	}
	if !(repository.Remote{ID: 1, FullName: target}).Valid() {
		return "invalid-target", 0
	}
	org, name, _ := strings.Cut(target, "/")
	marker := "Witchup project " + p.ID.String()
	check := func() (string, int64) {
		raw, err := invoke(root, "gh", "api", "--hostname", "github.com", "repos/"+target)
		if err != nil {
			return "pending-verification", 0
		}
		var result struct {
			ID          int64
			Private     bool
			Description string
			Name        string `json:"full_name"`
		}
		if json.Unmarshal([]byte(raw), &result) != nil || result.ID <= 0 || !result.Private || !strings.EqualFold(result.Name, target) || result.Description != marker {
			return "conflict", 0
		}
		return "verified", result.ID
	}
	file := filepath.Join(state, p.ID.String()+".remote")
	if saved, e := os.ReadFile(file); e == nil {
		if string(saved) != target {
			return "conflict", 0
		}
		return check()
	} else if !os.IsNotExist(e) {
		return "pending-verification", 0
	}
	if legacyState != "" {
		if legacy := filepath.Join(legacyState, p.ID.String()+".remote"); legacy != file {
			if saved, e := os.ReadFile(legacy); e == nil {
				if string(saved) != target {
					return "conflict", 0
				}
				return check()
			} else if !os.IsNotExist(e) {
				return "pending-verification", 0
			}
		}
	}
	if status, id := check(); status != "pending-verification" {
		return status, id
	}
	if _, err := invoke(root, "gh", "api", "--hostname", "github.com", "orgs/"+org); err != nil {
		return "waiting-access", 0
	}
	f, e := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "pending-verification", 0
	}
	_, e = f.WriteString(target)
	if f.Close() != nil || e != nil {
		return "pending-verification", 0
	}
	_, _ = invoke(root, "gh", "api", "--hostname", "github.com", "--method", "POST", "orgs/"+org+"/repos", "-f", "name="+name, "-F", "private=true", "-f", "description="+marker)
	return check()
}

func initialize(dir, root, target string, apply bool, p projectSetup) (setupResult, error) {
	result := setupResult{Files: map[string]string{}, Remote: "not-configured", Target: target}
	if p.ID == uuid.Nil || !filepath.IsAbs(root) {
		return result, invalid
	}
	real, err := filepath.EvalSymlinks(root)
	raw, rawErr := os.Lstat(root)
	resolved, resolvedErr := os.Stat(real)
	if err != nil || rawErr != nil || resolvedErr != nil || !raw.IsDir() || raw.Mode()&os.ModeSymlink != 0 || !os.SameFile(raw, resolved) {
		return result, invalid
	}
	git := func(args ...string) (string, error) { return runTool(real, "git", args...) }
	top, e := git("rev-parse", "--show-toplevel")
	topInfo, topErr := os.Stat(filepath.FromSlash(top))
	if e == nil && (topErr != nil || !os.SameFile(topInfo, resolved)) {
		return result, errors.New("select the repository root")
	}
	_, existing := os.Lstat(filepath.Join(real, ".git"))
	if e != nil && !os.IsNotExist(existing) {
		return result, errors.New("repository needs review")
	}
	if e == nil {
		result.Git = "existing"
	} else {
		result.Git = "uninitialized"
	}
	if p.Repository.URL != "" && p.Repository.ID == 0 {
		result.Remote = "unverified"
		result.Target = p.Repository.URL
		target = ""
	}
	if p.Repository.ID != 0 {
		result.Remote = "bound"
		result.RepositoryID = p.Repository.ID
		result.Target = p.Repository.Name
	}
	if remote, err := git("remote", "get-url", "origin"); err == nil {
		if p.Repository.ID != 0 && !remoteMatches(remote, p.Repository.Name) {
			return result, errors.New("origin mismatch")
		}
		if p.Repository.ID == 0 {
			result.Remote = "existing-origin"
		}
		target = ""
	}
	fs, err := os.OpenRoot(real)
	if err != nil {
		return result, err
	}
	defer fs.Close()
	id, _, err := setupIdentity(fs, "")
	if err != nil {
		return result, err
	}
	if id != "" && id != p.ID.String() {
		return result, errors.New("setup project differs from checkout identity")
	}
	files := templates(p)
	var paths []string
	for path := range files {
		full := filepath.Join(real, path)
		if path == "docs/CHANGELOG.md" {
			if info, e := os.Lstat(filepath.Dir(full)); e == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
				return result, invalid
			}
		}
		if _, err := os.Lstat(full); err == nil {
			result.Files[path] = "preserved"
		} else if os.IsNotExist(err) {
			result.Files[path] = "missing"
			paths = append(paths, path)
		} else {
			return result, err
		}
	}
	if !apply {
		return result, nil
	}
	sort.Strings(paths)
	if e != nil {
		if _, err = git("init", "-b", "main"); err != nil {
			return result, err
		}
		result.Git = "initialized"
	}
	if len(paths) > 0 {
		if _, err = git("rev-parse", "--verify", "HEAD"); err == nil {
			if dirty, e := git("status", "--porcelain"); e != nil || dirty != "" {
				return result, errors.New("use a clean setup worktree")
			}
			result.Branch = "codex/setup-" + p.ID.String()
			current, _ := git("branch", "--show-current")
			if current != result.Branch {
				if _, err = git("switch", "-c", result.Branch); err != nil {
					return result, err
				}
			}
		}
		for _, path := range paths {
			full := filepath.Join(real, path)
			if err = os.MkdirAll(filepath.Dir(full), 0755); err != nil {
				return result, err
			}
			f, e := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
			if e != nil {
				return result, e
			}
			_, e = f.WriteString(files[path])
			if f.Close() != nil || e != nil {
				return result, errors.New("verify incomplete file")
			}
			result.Files[path] = "created"
		}
	}
	if target != "" && p.Repository.ID == 0 {
		state := writeJoin(dir, "initialization")
		if err = os.MkdirAll(state, 0700); err != nil {
			return result, err
		}
		result.Remote, result.RepositoryID = ensureRemote(real, state, legacyJoin(dir, "initialization"), target, p, runTool)
		if result.Remote == "verified" {
			if _, err = git("remote", "add", "origin", "https://github.com/"+target+".git"); err != nil {
				return result, err
			}
		}
	}
	return result, nil
}
func setupCommand(p profile, args []string, dir string, stdout io.Writer) error {
	if len(args) < 3 || len(args) > 4 || args[1] != "preview" && args[1] != "apply" {
		return invalid
	}
	out, err := p.call("overview", remote.Request{})
	if err != nil {
		return err
	}
	var project projectSetup
	if json.Unmarshal(out.Context, &project) != nil || project.ID != p.Project {
		return invalid
	}
	target := ""
	if len(args) == 4 {
		target = args[3]
	}
	result, err := initialize(dir, args[2], target, args[1] == "apply", project)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(result)
}
