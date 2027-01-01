package main

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/core/repository"
)

var errNoCheckout = errors.New("no project checkout")

type checkoutFile struct {
	diagnostic bool
	ProjectKey string
	Root       string
	Path       string
	ID         uuid.UUID
	Slug       string
	HubURL     string
	Remote     string
	WorkDir    string
}

func findCheckout(start string) (checkoutFile, error) {
	if start == "" {
		var err error
		start, err = os.Getwd()
		if err != nil {
			return checkoutFile{}, err
		}
	}
	dir, err := filepath.Abs(start)
	if err != nil {
		return checkoutFile{}, err
	}
	for {
		configPath := filepath.Join(dir, ".wumode", "config.json")
		if info, err := os.Lstat(configPath); err == nil {
			if !info.Mode().IsRegular() {
				return checkoutFile{}, invalid
			}
			config, err := readProjectConfig(configPath)
			if err != nil {
				return checkoutFile{}, err
			}
			id, _ := config.projectID()
			return checkoutFile{
				Root: dir,
				Path: configPath,
				ID:   id, ProjectKey: config.ProjectKey,
				Slug:    config.Slug,
				HubURL:  config.HubURL,
				Remote:  checkoutRemote(dir),
				WorkDir: start,
			}, nil
		} else if !os.IsNotExist(err) {
			return checkoutFile{}, err
		}
		path := filepath.Join(dir, ".wumode", "project.yaml")
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			parsed, err := readProjectYAML(path)
			if err != nil {
				return checkoutFile{}, err
			}
			parsed.Root = dir
			parsed.Path = path
			parsed.WorkDir = start
			parsed.Remote = checkoutRemote(dir)
			return parsed, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if gitRoot, ok := findGitRoot(start); ok {
		remote := checkoutRemote(gitRoot)
		if remote != "" {
			return checkoutFile{
				Root:    gitRoot,
				WorkDir: start,
				Remote:  remote,
			}, nil
		}
	}
	return checkoutFile{}, errNoCheckout
}

func findGitRoot(start string) (string, bool) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func readProjectYAML(path string) (checkoutFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return checkoutFile{}, err
	}
	defer f.Close()
	return scanProjectYAML(bufio.NewScanner(f))
}

func scanProjectYAML(scan *bufio.Scanner) (checkoutFile, error) {
	var out checkoutFile
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return checkoutFile{}, invalid
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch key {
		case "project_id":
			if out.ID != uuid.Nil {
				return checkoutFile{}, invalid
			}
			id, err := uuid.Parse(value)
			if err != nil || id == uuid.Nil || id.String() != value {
				return checkoutFile{}, invalid
			}
			out.ID = id
		case "project_key":
			if out.ProjectKey != "" || !briefKey.MatchString(value) {
				return checkoutFile{}, invalid
			}
			out.ProjectKey = value
		case "project_slug":
			if out.Slug != "" || !validSlug(value) {
				return checkoutFile{}, invalid
			}
			out.Slug = value
		}
	}
	if err := scan.Err(); err != nil {
		return checkoutFile{}, err
	}
	if out.ID == uuid.Nil && out.Slug == "" {
		return checkoutFile{}, invalid
	}
	return out, nil
}

func validSlug(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for i, r := range value {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' && i > 0 {
			continue
		}
		return false
	}
	return true
}

func checkoutRemote(root string) string {
	cmd := exec.Command("git", "-C", root, "remote", "get-url", "origin")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func githubFullName(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimRight(raw, "/")
	raw = strings.TrimSuffix(raw, ".git")
	raw = strings.TrimRight(raw, "/")
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "https://github.com/"):
		return raw[len("https://github.com/"):]
	case strings.HasPrefix(raw, "git@github.com:"):
		return raw[len("git@github.com:"):]
	case strings.HasPrefix(lower, "ssh://git@github.com/"):
		return raw[len("ssh://git@github.com/"):]
	default:
		return ""
	}
}

func canonicalRemoteName(fullName string) string { return strings.ToLower(fullName) }
func remoteMatches(raw, fullName string) bool {
	if raw == "" || fullName == "" {
		return false
	}
	if (repository.Remote{ID: 1, FullName: fullName}).CheckURL(raw) == nil {
		return true
	}
	got := githubFullName(raw)
	return got != "" && repository.ValidFullName(fullName) &&
		canonicalRemoteName(got) == canonicalRemoteName(fullName)
}
