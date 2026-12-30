package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Discovery never requests personal entries, exports bodies, or writes a cache.
// The workspace preference switch is not proof that a preference applies.
type memoryOrigins struct {
	Project  uuid.UUID `json:"project_id"`
	Rules    string    `json:"rules"`
	Pinned   []ruleRef `json:"published"`
	Personal string    `json:"personal"`
	Shared   string    `json:"shared"`
	Commit   string    `json:"commit,omitempty"`
	Document string    `json:"document_id,omitempty"`
	Next     string    `json:"next"`
}
type ruleRef struct {
	Spaces   []string  `json:"spaces,omitempty"`
	Fixed    bool      `json:"fixed,omitempty"`
	Kind     string    `json:"kind"`
	Source   uuid.UUID `json:"source_project"`
	Adoption int64     `json:"adoption,omitempty"`
	ID       uuid.UUID `json:"document_id"`
	Revision int64     `json:"revision"`
}

func (r ruleRef) validScope() bool {
	if r.Kind == "instruction" && (len(r.Spaces) > 0 || r.Fixed) {
		return false
	}
	for _, s := range r.Spaces {
		if len(s) == 0 || len(s) > 128 {
			return false
		}
		for _, c := range s {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return false
			}
		}
	}
	return true
}

func (p profile) memorySources(status remote.Response, call packCall, fetch func(string, []byte) ([]byte, error), out io.Writer) error {
	var st struct {
		Workspace uuid.UUID `json:"workspace_id"`
		Project   uuid.UUID `json:"project_id"`
	}
	if json.Unmarshal(status.Context, &st) != nil || st.Workspace == uuid.Nil || st.Project != p.Project || status.Session == uuid.Nil || status.Device.String() != p.Native {
		return memoryDenied
	}
	caps, err := validateCatalog(call, p.Project, status, st.Workspace)
	if err != nil {
		return err
	}
	can := func(name, target, entry string) bool {
		op := caps.Operations[name]
		return op.Target == target && op.Entry == entry && (op.Status == "available" || op.Status == "conditional")
	}
	read := func(in remote.Request, dst any) error {
		r, err := call("manage", in)
		if err != nil {
			return err
		}
		if r.Session != status.Session || r.Device != status.Device || json.Unmarshal(r.Context, dst) != nil {
			return memoryDenied
		}
		return nil
	}
	m := memoryOrigins{Project: p.Project, Rules: "unknown", Pinned: []ruleRef{}, Personal: "unknown", Shared: "unavailable", Next: "Keep project rules. Pause decisions relying on shared guidance until memory status and local-charter succeed."}
	if can("projects.foundations", "project", "manage foundations") {
		var f struct {
			Version int
			Project uuid.UUID `json:"project_id"`
			Status  string
			Sources []ruleRef
		}
		if err = read(remote.Request{Kind: "foundations"}, &f); err != nil {
			return err
		}
		if f.Version != 1 || f.Project != p.Project || f.Sources == nil {
			return memoryDenied
		}
		switch f.Status {
		case "available", "unconfigured", "incomplete", "conflict":
			m.Rules = f.Status
		default:
			return invalid
		}
		for _, ref := range f.Sources {
			if !ref.validScope() {
				return invalid
			}
			if ref.ID == uuid.Nil || ref.Revision <= 0 || ref.Source == uuid.Nil {
				return invalid
			}
			switch ref.Kind {
			case "instruction":
				if ref.Source != p.Project {
					return memoryDenied
				}
			case "charter.local", "charter.inherited":
				if ref.Adoption <= 0 {
					return invalid
				}
			default:
				return invalid
			}
		}
		m.Pinned = f.Sources
	}
	if can("memory.personal.capabilities", "workspace", "memory work personal capabilities") {
		var v struct {
			Personal bool
			Settings struct {
				Preferences *bool
				Mode        string
			}
		}
		if err = read(remote.Request{Kind: "memory_read", Task: json.RawMessage(`{"Action":"capabilities","Scope":"personal"}`)}, &v); err != nil {
			return err
		}
		if !v.Personal {
			return memoryDenied
		}
		if v.Settings.Preferences != nil {
			if !*v.Settings.Preferences || v.Settings.Mode == "off" {
				m.Personal = "off"
			} else if (v.Settings.Mode == "candidate" || v.Settings.Mode == "auto") && can("memory.personal.preferences", "workspace", "memory work personal preferences") {
				m.Personal = "advisory_only"
			}
		}
	}
	encode := func() error {
		if m.Rules == "conflict" || m.Rules == "incomplete" {
			m.Next += " Review conflicting or incomplete project sources before deciding."
		}
		if m.Rules == "unknown" {
			m.Next += " Project sources unavailable here. Check overview and current context."
		}
		return json.NewEncoder(out).Encode(m)
	}
	if !can("memory.capabilities", "project", "manage memory_read capabilities") || !can("memory.local-charter", "project", "memory local-charter") {
		return encode()
	}
	head := func() (string, error) {
		var c struct {
			LocalGit bool
			Head     string
			Personal bool
		}
		if err := read(remote.Request{Kind: "memory_read", Task: json.RawMessage(`{"Action":"capabilities"}`)}, &c); err != nil {
			return "", err
		}
		if c.Personal {
			return "", memoryDenied
		}
		if _, err := hex.DecodeString(c.Head); !c.LocalGit || len(c.Head) != 40 || err != nil {
			return "", nil
		}
		return c.Head, nil
	}
	commit, err := head()
	if err != nil {
		return err
	}
	if commit == "" {
		return encode()
	}
	id, err := p.sharedReference(commit, fetch)
	switch {
	case errors.Is(err, memoryDenied):
		return err
	case errors.Is(err, memoryMissing):
		m.Shared = "not_visible"
	case errors.Is(err, memoryChanged), errors.Is(err, memoryLag):
		m.Shared = "index_changed"
	case err == nil:
		now, err := head()
		if err != nil {
			return err
		}
		if now != commit {
			m.Shared = "index_changed"
			break
		}
		m.Shared, m.Commit, m.Document = "verified", commit, id
		m.Next = "Review published rules and memory local-charter. Personal hints never override either or grant access."
	}
	return encode()
}

// A missing legacy alias may be retried only after a real 404. Revocation,
// conflicts and stale snapshots must not issue another document request.
func (p profile) sharedReference(commit string, fetch func(string, []byte) ([]byte, error)) (string, error) {
	for _, id := range []string{charterID, legacyCharterID} {
		search, err := p.searchCharter(commit, id, fetch)
		if err != nil {
			if search.Commit != "" && search.Commit != commit {
				return "", memoryChanged
			}
			return "", err
		}
		doc, _, err := p.fetchCharterDocument(search, id, fetch)
		if errors.Is(err, memoryMissing) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !validCharterDocument(doc, id, search) {
			return "", invalid
		}
		return id, nil
	}
	return "", memoryMissing
}
