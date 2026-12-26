package main

import (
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

const instructionStart = "<!-- wumode:workflow:start -->"
const instructionEnd = "<!-- wumode:workflow:end -->"
const workflowHint = `## WuMode project workflow
- For questions, read only. Do not create or claim a ticket on session start.
- For changes, check the project's current instructions and match the requested goal to an existing ticket. If Deck manages this run, leave ticket operations and delivery to Deck.
- With an authorized WuMode CLI, keep the same session and project prefix. Use wumode next for candidates, then check the selected ticket's context, ownership and dependencies. Never start the first item by default.
- Without the CLI, open the matching project in WuMode Hub → Board. Reuse an existing ticket or record new work when project rules require it. If access is missing, ask for the project entry, not credentials.
- Keep changes on a work branch and open a PR against the configured target. If a direct push was rejected, keep your commits, push a work branch and link the PR to the correct ticket in Hub. Record any late association truthfully.`
const pullRequestHint = `## WuMode
- Related ticket (when required by project policy)
- What changed and why
- Verification and remaining gaps`

func managedContent(old []byte, hint string) ([]byte, error) {
	s := string(old)
	nl := "\n"
	if strings.Contains(s, "\r\n") {
		nl = "\r\n"
	}
	block := instructionStart + nl + strings.ReplaceAll(hint, "\n", nl) + nl + instructionEnd
	start, end := strings.Index(s, instructionStart), strings.Index(s, instructionEnd)
	if start < 0 && end < 0 {
		if s != "" && !strings.HasSuffix(s, "\n") {
			s += nl
		}
		if s != "" {
			s += nl
		}
		return []byte(s + block + nl), nil
	}
	if start < 0 || end < start || strings.Count(s, instructionStart) != 1 || strings.Count(s, instructionEnd) != 1 {
		return nil, fmt.Errorf("conflicting WuMode markers; inspect manually")
	}
	return []byte(s[:start] + block + s[end+len(instructionEnd):]), nil
}

// Apply one file per digest. An existing template is never replaced wholesale.
func workflowHintCommand(cwd string, args []string, out io.Writer) error {
	path, hint := "AGENTS.md", workflowHint
	if len(args) > 0 && args[0] == "--pr-template" {
		path, hint = ".github/pull_request_template.md", pullRequestHint
		args = args[1:]
	}
	if !(len(args) == 1 && args[0] == "--plan" || len(args) == 2 && args[0] == "--apply") {
		return invalid
	}
	root, ok := findGitRoot(cwd)
	if !ok {
		return errNoCheckout
	}
	fs, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer fs.Close()
	if path != "AGENTS.md" {
		if info, e := fs.Lstat(".github"); e == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
			return invalid
		} else if e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	read := func() ([]byte, os.FileMode, bool, error) {
		info, e := fs.Lstat(path)
		if errors.Is(e, os.ErrNotExist) {
			return nil, 0644, false, nil
		}
		if e != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return nil, 0, false, invalid
		}
		b, e := fs.ReadFile(path)
		return b, info.Mode().Perm(), true, e
	}
	old, mode, exists, err := read()
	if err != nil {
		return err
	}
	updated, err := managedContent(old, hint)
	if err != nil {
		return err
	}
	plan := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%t\x00%o\x00%x\x00%x", root, path, exists, mode, sha256.Sum256(old), sha256.Sum256(updated)))))
	changed := !bytes.Equal(old, updated)
	if len(args) == 2 {
		if args[1] != plan {
			return fmt.Errorf("file or plan changed; preview again")
		}
		if changed {
			dir := filepath.Dir(path)
			if dir != "." {
				if e := fs.Mkdir(dir, 0755); e != nil && !errors.Is(e, os.ErrExist) {
					return e
				}
			}
			tmp := filepath.Join(dir, ".wumode-"+uuid.NewString()+".tmp")
			f, e := fs.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if e != nil {
				return e
			}
			defer fs.Remove(tmp)
			_, e = f.Write(updated)
			if e == nil {
				e = f.Sync()
			}
			ce := f.Close()
			if e != nil {
				return e
			}
			if ce != nil {
				return ce
			}
			now, perm, present, e := read()
			if e != nil || present != exists || mode != perm || !bytes.Equal(now, old) {
				return fmt.Errorf("concurrent edit; preview again")
			}
			if exists {
				e = fs.Rename(tmp, path)
			} else {
				e = fs.Link(tmp, path)
			}
			if e != nil {
				return e
			}
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"file": path, "changed": changed, "mode": args[0], "plan": plan, "managed_content": hint})
}
