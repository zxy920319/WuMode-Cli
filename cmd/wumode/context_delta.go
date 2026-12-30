package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func bindingDigest(parts ...any) string {
	raw, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// Keep explicit boolean scopes compatible with the original binding,
// and distinguish the new charter-only permission from both of them.
func (req packRequest) sharedBinding() any {
	if req.AutoCharter {
		return "project-charter"
	}
	return req.Shared
}

// Ownership can change without changing the ticket definition. Track it separately
// from content revisions so an ordinary edit still produces a useful delta.
type executionScope struct {
	Assigned, Busy         bool
	Execution, Continuable uuid.UUID
}

func scopeOf(r remote.Response) executionScope {
	s := executionScope{Assigned: r.Assigned, Busy: r.Busy}
	if r.Execution != nil {
		s.Execution = *r.Execution
	}
	if r.Continuable != nil {
		s.Continuable = *r.Continuable
	}
	return s
}

func (req packRequest) baselineBinding(ticket, native string, who readerIdentity, scope executionScope, b pack.Basis) string {
	// Older manifests do not establish topic scope or execution ownership.
	return bindingDigest("wumode/context-baseline/2", ticket, native, who, scope, req.Purpose, req.Memory, req.sharedBinding(), req.Topics, b.CompilerVersion, b.PolicyVersion)
}

// Compile against the current identity before opening any stored baseline.
// Only the explicit save command can reach SaveManifest.
func baselineOperation(dir, native string, p profile, route projectAccess, req packRequest, call packCall, mem memoryOpener, out io.Writer) error {
	current := req
	delta := req.Mode == "delta"
	if delta {
		// Budget the resulting change list independently from the fresh source read.
		current.Mode = "full"
		current.Budget = 128000
	}
	var saved string
	var scope executionScope
	observe := func(action string, q remote.Request) (remote.Response, error) {
		r, err := call(action, q)
		if err == nil && action == "context" && q.Kind == "" {
			scope = scopeOf(r)
		}
		return r, err
	}
	result, err := readPackWith(current, p.Project, route, observe, func(who readerIdentity, in pack.Input, full pack.Result) (pack.Result, error) {
		var zero pack.Result
		if full.Status != "complete" || full.Mode != "full" {
			return zero, pack.Fail("required_unavailable")
		}
		b := full.Basis
		ticket := bindingDigest(p.Origin, who.Workspace, who.Project, b.TicketID)
		binding := req.baselineBinding(ticket, native, who, scope, b)
		if delta {
			m, err := ReadManifest(dir, req.Baseline, binding)
			if err != nil || m.Ticket != ticket {
				return zero, pack.Fail("baseline_required")
			}
			return pack.Delta(in, full, m.Entries, pack.Options{Mode: "delta", Purpose: req.Purpose, Format: req.Format, Budget: req.Budget})
		}
		if req.Viewed == "" || full.ContentID != req.Viewed {
			return zero, pack.Fail("source_changed")
		}
		entries, err := pack.Manifest(in, full)
		if err != nil {
			return zero, err
		}
		m := baselineManifest{ID: uuid.NewString(), Created: time.Now().UTC(), Binding: binding, Ticket: ticket, Content: full.ContentID, Entries: entries}
		if err = SaveManifest(dir, m); err != nil {
			return zero, pack.Fail("baseline_required")
		}
		saved = m.ID
		return zero, nil
	}, mem)
	if err != nil || delta {
		return writePack(out, result, err)
	}
	return json.NewEncoder(out).Encode(map[string]string{"baseline_id": saved})
}
