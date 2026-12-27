package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type ideaPage struct {
	Items []linkedIdea
	Next  *int `json:"next_offset"`
}
type linkedIdea struct {
	ID            uuid.UUID
	Title, Status string
	Version       int64 `json:"content_version"`
	Linked        int64 `json:"linked_version"`
	Sections      map[string][]string
	Truncated     bool
}
type ideaNote struct {
	Kind, Section, Text, Attribution, Source string
	Version, Corrects                        int64
	Unverified                               bool
}
type ideaDetail struct {
	ID                               uuid.UUID
	Version                          int64
	Original, Status, Title, Summary string
	Context                          []ideaNote
	Last                             *ideaNote `json:"last_note"`
}

func gap(in *pack.Input, k, why string) {
	g := pack.Gap{Kind: k, Reason: why}
	if !slices.Contains(in.Missing, g) {
		in.Missing = append(in.Missing, g)
	}
}

func addRecall(in *pack.Input, b pack.Block) {
	safe := packURL.ReplaceAllString(privateLine.ReplaceAllString(b.Text, "[已隐藏]"), "[已隐藏]")
	if safe != b.Text {
		gap(in, b.Kind, "redacted")
	}
	b.Text = safe
	in.Blocks = append(in.Blocks, b)
}

// Restrict management reads to the operations used by this reader.
func (r packReader) readRelated(q remote.Request) (remote.Response, error) {
	var zero remote.Response
	switch q.Kind {
	case "idea_get":
		if !r.identity.GetIdea {
			return zero, errDenied
		}
	case "idea_version":
		if !r.identity.VersionIdea {
			return zero, errDenied
		}
	case "idea_evidence":
		if !r.identity.Evidence {
			return zero, errDenied
		}
	case "memory_read":
		if !r.identity.Memory || string(q.Task) != `{"Action":"capabilities"}` {
			return zero, errDenied
		}
	default:
		return zero, errDenied
	}
	res, err := r.call("manage", q)
	if err != nil {
		return zero, err
	}
	if res.Device != r.identity.Device || res.Session != r.identity.Session {
		return zero, errDenied
	}
	return res, nil
}

func (r packReader) page(initial remote.Response, offset int) (*ideaPage, error) {
	row, err := r.read(remote.Request{Ticket: *initial.Ticket, Snapshot: *initial.Snapshot, Offset: offset})
	if err != nil {
		return nil, err
	}
	var v packView
	if json.Unmarshal(row.Context, &v) != nil || v.Ticket.Project != r.identity.Project || v.Ticket.ID != *initial.Ticket {
		return nil, errDenied
	}
	if row.Version != initial.Version || row.TicketKey != initial.TicketKey || row.State != initial.State || v.Ideas == nil {
		return nil, pack.Fail("source_changed")
	}
	return v.Ideas, nil
}

func (r packReader) recall(req packRequest, initial remote.Response, v packView, in *pack.Input) error {
	pages := []*ideaPage{}
	offset := 0
	details := 4
	quote := slices.Contains(req.Topics, "原话") || strings.Contains(v.Ticket.Definition.Goal, "原话") || strings.Contains(v.Ticket.Title, "原话")
	if quote && r.identity.Evidence {
		details -= 2
	}
	for p := v.Ideas; p != nil; {
		if len(p.Items) == 0 || len(p.Items) > 4 {
			return pack.Fail("source_changed")
		}
		if in.Basis.IdeaVersions == nil {
			in.Basis.IdeaVersions = map[string]int64{}
		}
		pages = append(pages, p)
		for _, i := range p.Items {
			if i.ID == uuid.Nil || i.Version < i.Linked || i.Linked < 1 || in.Basis.IdeaVersions[i.ID.String()] != 0 {
				return pack.Fail("source_changed")
			}
			in.Basis.IdeaVersions[i.ID.String()] = i.Version
			if err := r.background(i, in, &details); err != nil {
				return err
			}
		}
		if p.Next == nil {
			break
		}
		if *p.Next != offset+len(p.Items) {
			return pack.Fail("source_changed")
		}
		if len(pages) == 8 {
			gap(in, "idea", fmt.Sprintf("continue_context_offset_%d", *p.Next))
			break
		}
		offset = *p.Next
		var err error
		p, err = r.page(initial, offset)
		if err != nil {
			return err
		}
	}
	if err := r.knowledge(req, v, in); err != nil {
		return err
	}
	if quote && v.Ideas != nil {
		if err := r.quote(v.Ticket.ID, in); err != nil {
			return err
		}
	}
	// Context rereads page zero. The row version alone cannot detect later
	// changes to linked notes or the removal of a link on another page.
	for i := 1; i < len(pages); i++ {
		again, err := r.page(initial, *pages[i-1].Next)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(again, pages[i]) {
			return pack.Fail("source_changed")
		}
	}
	return nil
}

func (r packReader) detail(i linkedIdea, historical bool, left *int, in *pack.Input) (*ideaDetail, error) {
	q := remote.Request{Kind: "idea_get", Object: i.ID}
	expected := i.Version
	if historical {
		q.Kind = "idea_version"
		q.ExactRevision = i.Linked
		expected = i.Linked
	}
	if *left == 0 {
		gap(in, "idea", "continue_"+q.Kind)
		return nil, nil
	}
	if historical && !r.identity.VersionIdea || !historical && !r.identity.GetIdea {
		gap(in, "idea", "unverified")
		return nil, nil
	}
	*left--
	res, err := r.readRelated(q)
	if err != nil {
		switch packFailure(err).Code {
		case "required_unavailable", "source_unavailable":
			gap(in, "idea", "unverified")
			return nil, nil
		default:
			return nil, err
		}
	}
	var d ideaDetail
	if json.Unmarshal(res.Context, &d) != nil || d.ID != i.ID || d.Version != expected || res.ContentVersion != expected || res.Version != expected || !historical && d.Status != i.Status {
		return nil, pack.Fail("source_changed")
	}
	return &d, nil
}

func (r packReader) background(i linkedIdea, in *pack.Input, left *int) error {
	id := i.ID.String()
	b := pack.Block{ID: "idea/" + id, Kind: "idea", Authority: "background", Rank: 10, Refs: []pack.SourceRef{{Source: "idea", ObjectID: id, Version: fmt.Sprint(i.Version), Locator: "current"}}}
	if i.Status == "Archived" {
		b.State = "archived"
		b.Text = "已归档，不用作当前依据"
		addRecall(in, b)
		return nil
	}
	if !slices.Contains([]string{"Inbox", "Active", "Parked", "Realized"}, i.Status) {
		gap(in, "idea", "unverified")
		return nil
	}
	lines := []string{fmt.Sprintf("关联时 v%d，当前 v%d · 摘要未核实", i.Linked, i.Version)}
	var current *ideaDetail
	var err error
	if i.Truncated || i.Linked != i.Version {
		current, err = r.detail(i, false, left, in)
		if err != nil {
			return err
		}
		if current == nil {
			b.State = "unverified"
			lines = append(lines, "详情未知，可用 idea_get 继续展开")
		}
	}
	conflict := func() { in.Conflicts = append(in.Conflicts, pack.Gap{Kind: b.ID, Reason: "dissent"}) }
	if current != nil {
		lines = append(lines, current.Title)
		if i.Linked != i.Version {
			old, err := r.detail(i, true, left, in)
			if err != nil {
				return err
			}
			if old == nil || old.Status == "Archived" {
				lines = append(lines, "关联时依据未知")
				gap(in, "idea", "unverified")
			} else {
				b.Refs = append(b.Refs, pack.SourceRef{Source: "idea", ObjectID: id, Version: fmt.Sprint(i.Linked), Locator: "linked"})
				// Never restore withdrawn notes or a replaced original from history.
				if old.Original != "" && current.Original == old.Original {
					lines = append(lines, "关联时动机 · "+old.Original)
				} else {
					lines = append(lines, "关联时原文已变更或未知")
				}
				for _, n := range old.Context {
					if !slices.ContainsFunc(current.Context, func(c ideaNote) bool { return n.Version == c.Version && n.Text == c.Text }) {
						lines = append(lines, fmt.Sprintf("v%d 的记录已更正或撤回", n.Version))
					}
				}
			}
		} else if current.Original != "" {
			lines = append(lines, "动机 · "+current.Original)
		}
		if current.Last != nil && current.Last.Kind == "withdraw" {
			b.State = "withdrawn"
			lines = append(lines, fmt.Sprintf("已撤回 v%d", current.Last.Corrects))
		}
		for _, n := range current.Context {
			if n.Kind == "withdraw" || n.Version < 1 || n.Version > i.Version {
				continue
			}
			label := "记录"
			switch n.Kind {
			case "suggestion", "candidate":
				label = "建议，未确认"
			case "decision":
				if n.Attribution == "user" && n.Source != "" && !n.Unverified {
					label = "用户决定记录"
				} else {
					label = "未核实"
				}
			case "dissent":
				label = "分歧"
				conflict()
			}
			if n.Unverified {
				label = "未核实"
			}
			if strings.EqualFold(n.Attribution, "assistant") || strings.EqualFold(n.Attribution, "AI") {
				label = "AI 建议"
			}
			if n.Corrects > 0 {
				label += fmt.Sprintf("，更正 v%d", n.Corrects)
			}
			lines = append(lines, fmt.Sprintf("v%d %s · %s", n.Version, label, n.Text))
		}
	} else if b.State == "" {
		lines = append(lines, i.Title)
		for _, key := range []string{"origin", "understanding", "decisions", "insights", "questions", "resume", "summary"} {
			for _, s := range i.Sections[key] {
				if strings.HasPrefix(s, "dissent · ") {
					conflict()
				}
				if strings.HasPrefix(s, "suggestion · ") || strings.HasPrefix(s, "candidate · ") {
					s = "建议，未确认 · " + s
				}
				lines = append(lines, s)
			}
		}
	}
	b.Text = strings.Join(lines, "\n")
	addRecall(in, b)
	return nil
}

func (r packReader) quote(ticket uuid.UUID, in *pack.Input) error {
	if !r.identity.Evidence {
		gap(in, "idea_evidence", "unverified")
		return nil
	}
	q := remote.Request{Kind: "idea_evidence", Object: ticket, Task: json.RawMessage(`{"speaker":"user"}`)}
	var first string
	for n := 0; n < 2; n++ {
		res, err := r.readRelated(q)
		if err != nil {
			if packFailure(err).Code == "required_unavailable" {
				gap(in, "idea_evidence", "unverified")
				return nil
			}
			return err
		}
		if n == 0 {
			first = string(res.Context)
		} else if first != string(res.Context) {
			return pack.Fail("source_changed")
		}
	}
	var d struct {
		Mode  string
		Items []struct {
			ID                                uuid.UUID
			Idea                              uuid.UUID `json:"idea_id"`
			Version                           int64     `json:"idea_version"`
			Speaker, Availability, Assessment string
			Snapshot                          struct{ Text, Status string }
		}
	}
	if json.Unmarshal([]byte(first), &d) == nil && d.Mode == "authorized_snapshot" {
		for _, e := range d.Items {
			id := e.Idea.String()
			if e.ID == uuid.Nil || e.Version <= 0 || in.Basis.IdeaVersions[id] != e.Version || e.Speaker != "user" || e.Availability != "available" || e.Snapshot.Text == "" || e.Assessment != e.Snapshot.Status || !slices.Contains([]string{"decision", "correction", "objection", "proposal"}, e.Assessment) {
				continue
			}
			if !slices.ContainsFunc(in.Blocks, func(b pack.Block) bool { return b.ID == "idea/"+id && b.State == "" }) {
				continue
			}
			addRecall(in, pack.Block{ID: "quote/" + e.ID.String(), Kind: "idea", Authority: "background", Rank: 9, Text: "获授权的用户摘录 · " + e.Assessment + " · " + e.Snapshot.Text, Refs: []pack.SourceRef{{Source: "idea", ObjectID: id, Version: fmt.Sprint(e.Version), Locator: "excerpt/" + e.ID.String()}}})
			return nil
		}
	}
	gap(in, "idea_evidence", "unverified")
	return nil
}
