package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type packCall func(string, remote.Request) (remote.Response, error)
type readerIdentity struct {
	Claim, Start, Plan                                bool
	Draft, Patch                                      string
	Overview, Context                                 bool
	Foundations                                       string
	Project, Workspace, Device, Session, Actor, Grant uuid.UUID
	GetIdea, VersionIdea, Evidence, Memory            bool
	Facts, Ledger                                     bool
}
type packReader struct {
	identity readerIdentity
	call     packCall
	memory   memoryOpener
}

func checkReader(project uuid.UUID, route projectAccess, call packCall) (readerIdentity, error) {
	return checkReaderFor(project, route, call, "context")
}
func checkReaderFor(project uuid.UUID, route projectAccess, call packCall, action string) (readerIdentity, error) {
	var zero readerIdentity
	s, err := call("status", remote.Request{})
	if err != nil {
		return zero, err
	}
	var status struct {
		Workspace uuid.UUID       `json:"workspace_id"`
		Project   uuid.UUID       `json:"project_id"`
		Grant     uuid.UUID       `json:"grant_id"`
		Version   int             `json:"capabilities_version"`
		Expires   time.Time       `json:"expires_at"`
		Scopes    map[string]bool `json:"project_scopes"`
		Memory    bool            `json:"memory_read"`
		Unified   bool            `json:"unified_device"`
		Facts     bool            `json:"context_facts_v1"`
	}
	if json.Unmarshal(s.Context, &status) != nil || status.Project != project || status.Workspace == uuid.Nil ||
		s.Device == uuid.Nil || s.Session == uuid.Nil || route.Device != uuid.Nil && s.Device != route.Device ||
		route.Workspace != uuid.Nil && status.Workspace != route.Workspace ||
		!status.Scopes["read"] || !time.Now().Before(status.Expires) {
		return zero, errDenied
	}
	if status.Version != 1 {
		return zero, pack.Fail("unsupported_version")
	}
	c, err := validateCatalog(call, project, s, status.Workspace)
	if err != nil {
		return zero, err
	}
	op, ok := c.Operations["board."+action]
	if !ok || op.Status == "unsupported" {
		return zero, pack.Fail("unsupported_version")
	}
	if op.Target != "project" || op.Entry != action || op.Status != "available" && op.Status != "conditional" {
		return zero, errDenied
	}
	allowed := func(kind string) bool {
		entry := c.Operations["ideas."+kind]
		return entry.Entry == "manage "+kind && entry.Target == "workspace" && (entry.Status == "available" || entry.Status == "conditional")
	}
	board := func(name string) bool {
		entry := c.Operations["board."+name]
		return entry.Entry == name && entry.Target == "project" && (entry.Status == "available" || entry.Status == "conditional")
	}
	foundation := c.Operations["projects.foundations"]
	state := foundation.Status
	if state != "" && state != "unsupported" && (foundation.Target != "project" || foundation.Entry != "manage foundations") {
		state = "denied"
	}
	draftAccess := func(kind string) string {
		op, ok := c.Operations["projects."+kind]
		if !ok || op.Status == "unsupported" {
			return "unsupported"
		}
		if op.Target == "project" && op.Entry == "manage "+kind && (op.Status == "available" || op.Status == "conditional") {
			return "available"
		}
		return "denied"
	}
	task := c.Operations["board.task"]
	return readerIdentity{Plan: status.Scopes["plan:write"] && task.Entry == "manage task" && task.Target == "project" && (task.Status == "available" || task.Status == "conditional"), Draft: draftAccess("foundation_draft"), Patch: draftAccess("foundation_patch"), Overview: board("overview"), Context: board("context"), Foundations: state, Project: project, Workspace: status.Workspace, Device: s.Device, Session: s.Session, Actor: c.Actor, Grant: status.Grant,
		Claim: status.Scopes["claim"], Start: status.Scopes["execution:start"], Facts: status.Facts && board("context-facts"), Ledger: board("evidence"),
		GetIdea: allowed("idea_get"), VersionIdea: allowed("idea_version"), Evidence: allowed("idea_evidence"), Memory: status.Memory && status.Unified}, nil
}

// Keep the only transport available to the projection limited to reads.
type TicketReader interface {
	Ticket(string, uuid.UUID) (remote.Response, error)
}
type PublicationReader interface {
	Page(uuid.UUID, uuid.UUID, uuid.UUID, int) (remote.Response, error)
}

func (r packReader) read(q remote.Request) (remote.Response, error) {
	v, err := r.call("context", q)
	if err != nil {
		return remote.Response{}, err
	}
	if v.Device != r.identity.Device || v.Session != r.identity.Session || v.Ticket == nil || *v.Ticket == uuid.Nil ||
		q.Ticket != uuid.Nil && *v.Ticket != q.Ticket {
		return remote.Response{}, errDenied
	}
	if v.Snapshot == nil || *v.Snapshot == uuid.Nil || q.Snapshot != uuid.Nil && *v.Snapshot != q.Snapshot {
		return remote.Response{}, pack.Fail("source_changed")
	}
	return v, nil
}
func (r packReader) Ticket(key string, id uuid.UUID) (remote.Response, error) {
	return r.read(remote.Request{TicketKey: key, Ticket: id})
}
func (r packReader) Page(ticket, snapshot, doc uuid.UUID, offset int) (remote.Response, error) {
	return r.read(remote.Request{Kind: "publication", Ticket: ticket, Snapshot: snapshot, Object: doc, Offset: offset})
}

type packDocument struct {
	ID       uuid.UUID `json:"id"`
	Revision int64     `json:"revision"`
	SHA      string    `json:"sha256"`
	Body     *string   `json:"body"`
	Bytes    *int      `json:"body_bytes"`
}

// Verify pages as a stream. The preview cites the verified version, never
// a concatenation of unchecked or partially loaded policy text.
func verifyDocument(reader PublicationReader, ticket, snapshot uuid.UUID, d packDocument, left *int, body *strings.Builder) error {
	invalidDoc := pack.Fail("publication_invalid")
	if d.ID == uuid.Nil || d.Revision < 1 || len(d.SHA) != 64 || (d.Body == nil) == (d.Bytes == nil) {
		return invalidDoc
	}
	hash := sha256.New()
	write := func(text string) {
		hash.Write([]byte(text))
		if body != nil {
			body.WriteString(text)
		}
	}
	if d.Body != nil {
		if len(*d.Body) > *left {
			return invalidDoc
		}
		*left -= len(*d.Body)
		write(*d.Body)
	} else {
		if *d.Bytes < 1 || *d.Bytes > *left {
			return invalidDoc
		}
		*left -= *d.Bytes
		total, offset := 0, 0
		for page := 0; ; page++ {
			if page >= 65 || offset > 1048576 {
				return invalidDoc
			}
			reply, err := reader.Page(ticket, snapshot, d.ID, offset)
			if err != nil {
				return err
			}
			var p struct {
				ID       uuid.UUID
				Revision int64
				SHA      string `json:"sha256"`
				Offset   *int
				Body     string
				Next     json.RawMessage
			}
			if json.Unmarshal(reply.Context, &p) != nil || p.ID != d.ID || p.Offset == nil || *p.Offset != offset || p.Body == "" || p.SHA != d.SHA || p.Revision != d.Revision {
				return invalidDoc
			}
			count := utf8.RuneCountInString(p.Body)
			total += len(p.Body)
			if count > 16384 || total > *d.Bytes {
				return invalidDoc
			}
			write(p.Body)
			if string(p.Next) == "null" {
				if total != *d.Bytes {
					return invalidDoc
				}
				break
			}
			var next int
			if json.Unmarshal(p.Next, &next) != nil || next != offset+count || total == *d.Bytes {
				return invalidDoc
			}
			offset = next
		}
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != d.SHA {
		return invalidDoc
	}
	return nil
}

func readPack(req packRequest, project uuid.UUID, route projectAccess, call packCall, memory ...memoryOpener) (pack.Result, error) {
	return readPackWith(req, project, route, call, nil, memory...)
}

type afterCompile func(readerIdentity, pack.Input, pack.Result) (pack.Result, error)

func readPackWith(req packRequest, project uuid.UUID, route projectAccess, call packCall, afterCompile afterCompile, memory ...memoryOpener) (pack.Result, error) {
	var pinned readerIdentity
	var id uuid.UUID
	if req.ID != "" {
		parsed, err := uuid.Parse(req.ID)
		if err != nil || parsed == uuid.Nil {
			return pack.Result{}, pack.Fail("invalid_input")
		}
		id = parsed
	}
	for attempt := 0; attempt < 2; attempt++ {
		who, err := checkReader(project, route, call)
		if err != nil {
			return pack.Result{}, err
		}
		if attempt > 0 && who != pinned {
			return pack.Result{}, errDenied
		}
		pinned = who
		reader := packReader{identity: who, call: call}
		if len(memory) > 0 {
			reader.memory = memory[0]
		}
		input, err := readChecked(req, project, &id, reader, reader)
		if err != nil {
			if packFailure(err).Code == "source_changed" {
				continue
			}
			return pack.Result{}, err
		}
		after, err := checkReader(project, route, call)
		if err != nil {
			return pack.Result{}, err
		}
		if after != who {
			return pack.Result{}, errDenied
		}
		if req.Mode != "pointer" && req.Memory == "required" && input.Basis.MemorySnapshot == "" {
			return pack.Result{}, pack.Fail("required_unavailable")
		}
		result, err := pack.Compile(input, pack.Options{Mode: req.Mode, Purpose: req.Purpose, Format: req.Format, Budget: req.Budget})
		if err != nil || afterCompile == nil {
			return result, err
		}
		return afterCompile(who, input, result)
	}
	return pack.Result{}, pack.Fail("source_changed")
}

func readChecked(req packRequest, project uuid.UUID, id *uuid.UUID, tickets TicketReader, pages PublicationReader) (pack.Input, error) {
	var zero pack.Input
	key := req.Key
	if *id != uuid.Nil {
		key = ""
	}
	r, err := tickets.Ticket(key, *id)
	if err != nil {
		return zero, err
	}
	if !ticketKeyPattern.MatchString(r.TicketKey) || req.Key != "" && req.Key != r.TicketKey {
		return zero, errDenied
	}
	*id = *r.Ticket
	var v packView
	if json.Unmarshal(r.Context, &v) != nil || v.Ticket.Project != project || v.Ticket.ID != *id {
		return zero, errDenied
	}
	in := pack.Input{TicketKey: r.TicketKey, Basis: pack.Basis{ProjectID: project.String(), TicketID: id.String(), SnapshotID: r.Snapshot.String(), State: r.State, RowVersion: r.Version}}
	reader, live := tickets.(packReader)
	var facts *checkedFacts
	if req.Mode != "pointer" {
		if !live || !reader.identity.Facts || !reader.identity.Ledger {
			return zero, pack.Fail("required_unavailable")
		}
		if err = v.projectMode(&in, r, pages, req); err != nil {
			return zero, err
		}
		facts, err = reader.projectFacts(req, r, v, &in)
		if err != nil {
			return zero, err
		}
		scoped := v
		if err = scoped.applyBasis(req, &in); err != nil {
			return zero, err
		}
		if err = reader.recall(req, r, scoped, &in); err != nil {
			return zero, err
		}
	}
	fresh, err := tickets.Ticket("", *id)
	if err != nil {
		return zero, err
	}
	var again packView
	if json.Unmarshal(fresh.Context, &again) != nil || again.Ticket.Project != project || again.Ticket.ID != *id {
		return zero, errDenied
	}
	if *fresh.Snapshot != *r.Snapshot || fresh.Version != r.Version || fresh.State != r.State || fresh.TicketKey != r.TicketKey ||
		fresh.LatestProgress != r.LatestProgress || fresh.ContextChanged != r.ContextChanged || scopeOf(fresh) != scopeOf(r) ||
		v.signature() != again.signature() {
		return zero, pack.Fail("source_changed")
	}
	if facts != nil {
		if err = reader.confirmFacts(fresh, *facts); err != nil {
			return zero, err
		}
	}
	return in, nil
}
