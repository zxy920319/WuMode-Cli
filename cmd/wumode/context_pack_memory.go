package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
)

type memorySpaces struct {
	Snapshot, Commit string
	Project          uuid.UUID `json:"project_id"`
	Spaces, Includes []string
}

func (s memorySpaces) visible(o memoryOrigin, shared bool) bool {
	switch o.Scope {
	case "project", "repository":
		return o.Project == s.Project.String() && o.Space == ""
	case "space":
		return shared && o.Project == "" && (slices.Contains(s.Spaces, o.Space) || slices.Contains(s.Includes, o.Space))
	case "global":
		return shared && o.Project == "" && o.Space == ""
	}
	return false
}

type memoryReply struct {
	Commit, Snapshot string
	Instructions     []struct {
		ID, Version, Text string
		Origin            memoryOrigin
	}
}

func (m memoryReply) check(in *pack.Input, head branchHead, v packView) error {
	snap, err := uuid.Parse(m.Snapshot)
	if err != nil || snap == uuid.Nil || snap.String() != m.Snapshot {
		return memoryInvalid
	}
	if head.Head != m.Commit || in.Basis.MemorySnapshot != "" && in.Basis.MemorySnapshot != m.Snapshot {
		return memoryChanged
	}
	in.Basis.MemorySnapshot = m.Snapshot
	in.Basis.MemoryCommit = m.Commit
	for _, i := range m.Instructions {
		d := v.Instruction
		if d == nil || i.Origin.Project != v.Ticket.Project.String() || i.Origin.Scope != "project" ||
			i.ID != "instruction:"+d.ID.String() || i.Version != fmt.Sprint(d.Revision) || d.SHA != fmt.Sprintf("%x", sha256.Sum256([]byte(i.Text))) {
			return memoryChanged
		}
	}
	return nil
}
func memoryReason(err error) string {
	switch {
	case errors.Is(err, memoryDenied), errors.Is(err, errDenied), errors.Is(err, coreHTTPError(401)), errors.Is(err, coreHTTPError(403)):
		return "denied"
	case errors.Is(err, memoryMissing), errors.Is(err, coreHTTPError(404)):
		return "not_found"
	case errors.Is(err, memoryInvalid), errors.Is(err, coreHTTPError(422)):
		return "limit"
	case errors.Is(err, memoryLag):
		return "index_lag"
	case errors.Is(err, memoryDown), errors.Is(err, coreHTTPError(503)):
		return "unavailable"
	default:
		return "offline"
	}
}

func (req packRequest) readsCharter(v packView) bool {
	return len(v.Principles) > 0 && req.Memory != "off" && (req.Shared || req.AutoCharter)
}

func (r packReader) knowledge(req packRequest, v packView, in *pack.Input) error {
	charter := req.readsCharter(v)
	if len(v.Principles) > 0 && !req.Shared {
		in.Blocks = slices.DeleteFunc(in.Blocks, func(b pack.Block) bool { return strings.HasPrefix(b.ID, "charter/") })
		in.Missing = slices.DeleteFunc(in.Missing, func(g pack.Gap) bool { return g.Kind == "charter" })
		if !charter {
			gap(in, "requirements", "restricted")
		} else {
			gap(in, "charter", "not_loaded")
		}
	}
	if req.Memory == "off" {
		return nil
	}
	plan := planRecall(req, v)
	if len(plan.Queries) == 0 && !charter {
		if req.Memory == "required" {
			return pack.Fail("required_unavailable")
		}
		return nil
	}
	if r.memory == nil || !r.identity.Memory {
		if req.Memory == "required" {
			return errDenied
		}
		gap(in, "memory", "denied")
		return nil
	}
	// No result, including refs and conflicts, escapes if the last check fails.
	var staged pack.Input
	client, err := r.memory(r.identity)
	if err == nil {
		defer client.close()
		err = r.retrieve(client, req, plan, v, &staged)
	}
	if err != nil {
		if errors.Is(err, memoryChanged) || errors.Is(err, coreHTTPError(409)) {
			return pack.Fail("source_changed")
		}
		why := memoryReason(err)
		if req.Memory == "required" {
			switch why {
			case "denied":
				return errDenied
			case "not_found":
				return pack.Fail("required_unavailable")
			case "limit":
				return pack.Fail("budget_required")
			}
			return pack.Fail("source_unavailable")
		}
		gap(in, "memory", why)
		return nil
	}
	if charter && slices.ContainsFunc(staged.Blocks, func(b pack.Block) bool { return b.Kind == "charter" }) {
		in.Blocks = slices.DeleteFunc(in.Blocks, func(b pack.Block) bool { return strings.HasPrefix(b.ID, "charter/") })
		in.Missing = slices.DeleteFunc(in.Missing, func(g pack.Gap) bool { return g.Kind == "charter" && g.Reason == "not_loaded" })
	}
	in.Basis.MemorySnapshot = staged.Basis.MemorySnapshot
	in.Basis.MemoryCommit = staged.Basis.MemoryCommit
	in.Blocks = append(in.Blocks, staged.Blocks...)
	in.Missing = append(in.Missing, staged.Missing...)
	in.Conflicts = append(in.Conflicts, staged.Conflicts...)
	return nil
}

func (r packReader) retrieve(c *memoryReadClient, req packRequest, p QueryPlan, v packView, in *pack.Input) error {
	if err := c.check(); err != nil {
		return err
	}
	head, err := r.activeHead()
	if err != nil {
		return err
	}
	data, err := c.read("spaces", nil)
	if err != nil {
		return err
	}
	var spaces memorySpaces
	if json.Unmarshal(data, &spaces) != nil || spaces.Project != r.identity.Project {
		return memoryDenied
	}
	if req.Mode == "full" && (spaces.Snapshot == "" || spaces.Commit == "") {
		return memoryMissing
	}
	if spaces.Commit != "" && spaces.Commit != head.Head {
		return memoryChanged
	}
	charterOnly := len(p.Queries) == 0 && req.readsCharter(v)
	if spaces.Snapshot != "" || spaces.Commit != "" {
		// Pin the first authorized view before expanding any result.
		if err = (memoryReply{Snapshot: spaces.Snapshot, Commit: spaces.Commit}).check(in, head, v); err != nil {
			return err
		}
	} else if charterOnly {
		// Older preview endpoints omit snapshot from spaces. Only use
		// the result envelope as a snapshot, never expand its hits.
		p.Queries = []string{charterID}
	}
	var lists [][]memoryHit
	for _, q := range p.Queries {
		raw, err := c.read("search", map[string]any{"query": q, "limit": 8, "include_shared": req.Shared})
		if err != nil {
			return err
		}
		var res struct {
			memoryReply
			Hits []memoryHit
		}
		if json.Unmarshal(raw, &res) != nil || len(res.Hits) > 8 || res.Hits == nil {
			return memoryInvalid
		}
		if err = res.check(in, head, v); err != nil {
			return err
		}
		if charterOnly {
			continue
		}
		var hits []memoryHit
		for _, h := range res.Hits {
			if !spaces.visible(h.Origin, req.Shared) || h.Document == charterID || h.Document == legacyCharterID {
				continue
			}
			if !documentID.MatchString(h.Document) || !validChunk.MatchString(h.Chunk) || h.Start <= 0 || h.End < h.Start {
				return memoryInvalid
			}
			hits = append(hits, h)
		}
		lists = append(lists, hits)
	}
	if req.readsCharter(v) {
		if err := readPrinciples(c, head, v, spaces, req, in); err != nil {
			return err
		}
	}
	hits, err := p.rank(lists)
	if err != nil {
		return err
	}
	if len(hits) == 0 && !charterOnly {
		gap(in, "memory", "no_hits")
	}
	type dedup struct {
		Scope  memoryOrigin
		Digest [32]byte
	}
	seen := map[dedup]int{}
	for i, h := range hits {
		raw, err := c.read("chunk", map[string]any{"chunk_id": h.Chunk, "snapshot": in.Basis.MemorySnapshot, "include_shared": req.Shared})
		if err != nil {
			return err
		}
		var res struct {
			memoryReply
			memoryHit
			Text string
		}
		if json.Unmarshal(raw, &res) != nil || res.memoryHit != h.memoryHit || strings.TrimSpace(res.Text) == "" {
			return memoryChanged
		}
		if err = res.check(in, head, v); err != nil {
			return err
		}
		if strings.HasPrefix(h.Document, "change:") && (h.End != h.Start || strings.Contains(strings.TrimRight(res.Text, "\r\n"), "\n")) {
			return memoryInvalid
		}
		ref := pack.SourceRef{Source: "memory", ObjectID: h.Document, Version: head.Head, Locator: fmt.Sprintf("%s:L%d-L%d", h.Chunk, h.Start, h.End)}
		key := dedup{h.Origin, sha256.Sum256([]byte(res.Text))}
		if pos, ok := seen[key]; ok {
			in.Blocks[pos].Refs = append(in.Blocks[pos].Refs, ref)
			continue
		}
		seen[key] = len(in.Blocks)
		b := pack.Block{ID: "memory/" + h.Chunk, Kind: "knowledge", Authority: "background", Rank: 30 + i, Text: res.Text, Refs: []pack.SourceRef{ref}}
		if h.direct {
			b.Rank = i
		}
		// Only an explicit relation marks disagreement. Matching words never
		// determine which publication is current.
		for _, line := range strings.Split(res.Text, "\n") {
			k, val, ok := strings.Cut(strings.TrimSpace(line), ":")
			if ok && slices.Contains([]string{"conflicts_with", "corrects", "supersedes", "superseded_by"}, k) && documentID.MatchString(strings.TrimSpace(val)) {
				b.State = "review"
				in.Conflicts = append(in.Conflicts, pack.Gap{Kind: b.ID, Reason: "explicit_relation"})
				break
			}
		}
		addMemoryBlock(in, b)
	}
	after, err := r.activeHead()
	if err != nil {
		return err
	}
	if after != head {
		return memoryChanged
	}
	raw, err := c.read("spaces", nil)
	if err != nil {
		return err
	}
	var live memorySpaces
	if json.Unmarshal(raw, &live) != nil || live.Project != spaces.Project {
		return memoryDenied
	}
	if req.Shared || req.readsCharter(v) {
		slices.Sort(spaces.Spaces)
		slices.Sort(live.Spaces)
		slices.Sort(spaces.Includes)
		slices.Sort(live.Includes)
		if !slices.Equal(spaces.Spaces, live.Spaces) || !slices.Equal(spaces.Includes, live.Includes) {
			return memoryDenied
		}
	}
	if spaces.Snapshot != "" || spaces.Commit != "" || live.Snapshot != "" || live.Commit != "" {
		if live.Snapshot != in.Basis.MemorySnapshot || live.Commit != head.Head || live.Snapshot != spaces.Snapshot || spaces.Commit != live.Commit {
			return memoryChanged
		}
	}
	return c.check()
}

func addMemoryBlock(in *pack.Input, b pack.Block) {
	if !privateLine.MatchString(b.Text) {
		b.Text = safePackLinks(b.Text)
	}
	addRecall(in, b)
}

func readPrinciples(c *memoryReadClient, head branchHead, v packView, spaces memorySpaces, req packRequest, in *pack.Input) error {
	for _, p := range v.Principles {
		if p.ID == uuid.Nil || p.Revision < 1 || !acceptedCharterSpace(p.Space) || !slices.Contains(spaces.Spaces, p.Space) || p.Body == "" || p.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte(p.Body))) {
			return memoryMissing
		}
	}
	query := map[string]any{"document_id": charterID, "snapshot": in.Basis.MemorySnapshot, "include_shared": true}
	id := charterID
	raw, err := c.read("document", query)
	if errors.Is(err, memoryMissing) {
		id = legacyCharterID
		query["document_id"] = id
		raw, err = c.read("document", query)
	}
	if err != nil {
		return err
	}
	if !validCharterDocument(raw, id, struct{ Commit, Snapshot string }{head.Head, in.Basis.MemorySnapshot}) {
		return memoryChanged
	}
	var doc struct {
		memoryReply
		Markdown string
		Origin   memoryOrigin
	}
	if json.Unmarshal(raw, &doc) != nil || !spaces.visible(doc.Origin, true) || !slices.Contains(spaces.Spaces, doc.Origin.Space) {
		return memoryDenied
	}
	if err = doc.check(in, head, v); err != nil {
		return err
	}
	for _, p := range v.Principles {
		text := fmt.Sprintf("已核对共享要求第 %d 版", p.Revision)
		if req.Mode == "full" {
			text = p.Body
		}
		addMemoryBlock(in, pack.Block{ID: "charter/" + p.ID.String(), Kind: "charter", Authority: "policy", Required: true, Text: text, Refs: []pack.SourceRef{{Source: "hub", ObjectID: p.ID.String(), Version: fmt.Sprint(p.Revision), Locator: "space_principles"}}})
	}
	text := "已核对共享正文和 Memory 主分支"
	if req.Mode == "full" {
		text = doc.Markdown
	}
	addMemoryBlock(in, pack.Block{ID: "charter/memory", Kind: "charter", Authority: "verified", Required: true, Text: text, Refs: []pack.SourceRef{{Source: "memory", ObjectID: id, Version: head.Head, Locator: "document"}}})
	return nil
}
