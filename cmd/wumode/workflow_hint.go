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

	"github.com/google/uuid"
)

const instructionStart = "<!-- wumode:workflow:start -->"
const instructionEnd = "<!-- wumode:workflow:end -->"
const workflowHint = `## WuMode project workflow
- For project kickoff or unresolved tradeoffs use wumode guide clarify. Ask only what changes the plan.
- For questions, read only. Confirm the project and run wumode brief --intent overview. Without access use the matching Hub project or ask for its entry, never credentials.
- Before changes recheck published Instructions and source versions. Follow brief guidance and verify shared terms via memory local-charter when needed. Resolve conflicts first. Keep the same session and project prefix.
- Only for requested changes, use wumode next or Hub Board to match the goal. Check current context, ownership and dependencies. Never start the first item by default. Leave Deck-managed ticket operations and delivery to Deck.
- Use a work branch and a PR against the configured target. After rejection keep commits, push a work branch and link the PR in Hub. Record late associations.
- Offline, use README.md, CONTRIBUTING.md and local build and test instructions. Cached rules may be stale. Reconnect and verify permissions before restricted operations.`
const pullRequestHint = `## WuMode
- Related ticket (when required by project policy)
- What changed and why
- Verification and remaining gaps`

func managedContent(old []byte, hint string) ([]byte, error) {
	next, _, err := planEntry(old, hint)
	return next, err
}

// Apply one file per digest. An existing template is never replaced wholesale.
func workflowHintCommand(cwd string, args []string, out io.Writer) error {
	path, hint := "AGENTS.md", workflowHint
	if len(args) > 0 && args[0] == "--pr-template" {
		path, hint = ".github/pull_request_template.md", pullRequestHint
		args = args[1:]
	}
	expected := ""
	if len(args) >= 2 && args[0] == "--project-id" {
		id, e := uuid.Parse(args[1])
		if e != nil || id == uuid.Nil || id.String() != args[1] {
			return invalid
		}
		expected = args[1]
		args = args[2:]
	}
	suggest := len(args) == 1 && args[0] == "--suggest" && path == "AGENTS.md"
	if !suggest && !(len(args) == 1 && args[0] == "--plan" || len(args) == 2 && args[0] == "--apply") {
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
	project, identity, err := setupIdentity(fs, expected)
	if err != nil {
		return err
	}
	if suggest {
		return setupSuggestions(fs, out)
	}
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
	updated, change, err := planEntry(old, hint)
	if err == nil && change.Action != "unchanged" {
		committed := trackedEntry(root, path)
		if change.Action == "append" {
			if entryMarker.Match(committed) {
				err = errors.New("previously tracked markers missing, review the Git diff before setup")
			}
		} else {
			_, base, e := planEntry(committed, hint)
			if e != nil || base.Local != change.Local || base.Baseline != change.Baseline {
				err = fmt.Errorf("line %d: managed section differs from Git HEAD, inspect the local diff", change.Line)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("%s: %w (local SHA256 %x, proposed block %s)", path, err, sha256.Sum256(old), change.Proposed)
	}
	plan := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%t\x00%o\x00%x\x00%x", root+"\x00"+identity+"\x00"+expected, path, exists, mode, sha256.Sum256(old), sha256.Sum256(updated)))))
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
			_, current, check := setupIdentity(fs, expected)
			if check != nil || identity != current {
				return fmt.Errorf("binding changed, preview again")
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
	return json.NewEncoder(out).Encode(map[string]any{"file": path, "changed": changed, "mode": args[0], "plan": plan, "managed_content": change.Addition, "diff": change, "project_id": project, "authority": "local preview only, verify live rules and grants in Hub", "requires_pr": changed})
}
