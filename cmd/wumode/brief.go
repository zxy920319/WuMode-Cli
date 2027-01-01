package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"io"
	"strings"
)

type summaryFields map[string]any
type briefResult struct {
	Source   string        `json:"source"`
	Verified summaryFields `json:"verified"`
	Reported string        `json:"reported_progress,omitempty"`
	Gaps     []string      `json:"unconfirmed"`
	Next     string        `json:"next"`
}

func (b *briefResult) text(key, s string) string {
	if strings.TrimSpace(s) == "" {
		b.Gaps = append(b.Gaps, key+" missing")
		return ""
	}
	safe := safePackLinks(privateLine.ReplaceAllString(s, "[redacted]"))
	if safe != s {
		b.Gaps = append(b.Gaps, key+" redacted")
	}
	r := []rune(safe)
	if len(r) > 180 {
		b.Gaps = append(b.Gaps, key+" shortened")
		return string(r[:180]) + "…"
	}
	return safe
}

func briefCommand(args []string, dir, native string, out io.Writer) error {
	a := packArgs(args)
	name := ""
	if len(a) >= 3 && a[1] == "--project" {
		if args[0] != "brief" || !validSlug(a[2]) {
			return invalid
		}
		name = a[2]
		a = append([]string{"brief"}, a[3:]...)
	}
	if len(a) > 1 && !strings.HasPrefix(a[1], "-") {
		if args[0] != "brief" {
			return invalid
		}
		call, r, err := briefRoute(dir, native, name)
		if err != nil {
			return err
		}
		return batchBrief(r.Project, r, call, a[1:], out)
	}
	key, intent, err := briefOptions(a)
	if err != nil {
		return err
	}
	var project uuid.UUID
	var call packCall
	var route projectAccess
	if name != "" || args[0] == "brief" && key != "" {
		call, route, err = briefRoute(dir, native, name)
		project = route.Project
	} else {
		var p profile
		p, route, err = packProfile(args, dir, native)
		project, call = p.Project, p.call
	}
	if err != nil {
		return err
	}
	if intent == "resume" {
		return resumePreview(project, route, key, call, out)
	}
	b, err := readBriefIntent(project, route, key, intent, call)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(b)
}

type compactResumeWriter struct{ io.Writer }

func resumePreview(project uuid.UUID, route projectAccess, key string, call packCall, out io.Writer) error {
	req := packRequest{Key: key, Mode: "preview", Purpose: "resume", Audience: "self", Format: "json", Budget: 32000, Memory: "off"}
	result, err := readPack(req, project, route, call)
	if _, ok := out.(compactResumeWriter); !ok || err != nil {
		return writePack(out, result, err)
	}
	if err = json.NewEncoder(out).Encode(result.ResumePreview(key)); err != nil {
		return err
	}
	if result.Status == "partial" {
		return packExit(7)
	}
	return nil
}

func readBrief(project uuid.UUID, route projectAccess, key string, call packCall) (briefResult, error) {
	return readBriefIntent(project, route, key, "", call)
}

func readBriefIntent(project uuid.UUID, route projectAccess, key, intent string, call packCall) (briefResult, error) {
	var zero briefResult
	action := "overview"
	if key != "" {
		action = "context"
	}
	who, err := checkReaderFor(project, route, call, action)
	if err != nil {
		return zero, err
	}
	b, err := loadCheckedBrief(who, action, key, intent, call)
	if err != nil {
		return zero, err
	}
	after, err := checkReaderFor(project, route, call, action)
	if err != nil {
		return zero, err
	}
	if after != who {
		return zero, errDenied
	}
	return b, nil
}

func loadCheckedBrief(who readerIdentity, action, key, intent string, call packCall) (briefResult, error) {
	var zero briefResult
	var description string
	project := who.Project
	f := summaryFields{"project_id": project, "workspace_id": who.Workspace}
	b := briefResult{Source: "board." + action, Verified: f, Gaps: []string{"Review full requirements and evidence before acting."}}
	if key == "" {
		r, err := call(action, remote.Request{})
		if err != nil {
			return zero, err
		}
		var o struct {
			ID         uuid.UUID
			Name, Goal string
			Revision   string `json:"instruction_revision"`
			Principles []struct {
				ID       uuid.UUID `json:"document_id"`
				Revision int64     `json:"revision"`
			}
		}
		if r.Device != who.Device || r.Session != who.Session || json.Unmarshal(r.Context, &o) != nil || o.ID != project {
			return zero, errDenied
		}
		description = o.Goal
		f["name"] = b.text("name", o.Name)
		f["goal"] = b.text("goal", o.Goal)
		f["instruction_revision"] = b.text("instruction_revision", o.Revision)
		f["principles"] = o.Principles
		b.Gaps = append(b.Gaps, "Project overview does not establish ticket ownership, blockers or acceptance.")
		b.Next = "Read overview for project rules. Use next to find candidates and brief --ticket KEY for current state. Confirm owner, dependencies and versions in context before any write."
	} else {
		reader := packReader{identity: who, call: call}
		r, err := reader.Ticket(key, uuid.Nil)
		if err != nil {
			return zero, err
		}
		var v packView
		if r.Ticket == nil || r.TicketKey != key || json.Unmarshal(r.Context, &v) != nil || v.Ticket.Project != project || v.Ticket.ID != *r.Ticket {
			return zero, errDenied
		}
		var flags struct {
			Ready *bool `json:"ready"`
		}
		if json.Unmarshal(r.Context, &flags) != nil {
			return zero, invalid
		}
		t := v.Ticket
		f["ticket_key"], f["ticket_id"], f["snapshot_id"] = key, t.ID, r.Snapshot
		if intent == "implement" {
			if projectBriefDefinition(f, t.Title, t.Definition) {
				b.Gaps = append(b.Gaps, "Ticket text redacted. Resolve missing requirements before acting.")
			}
		} else {
			f["title"], f["goal"] = b.text("title", t.Title), b.text("goal", t.Definition.Goal)
		}
		f["state"], f["row_version"], f["task_version"] = r.State, r.Version, t.Version
		f["context_changed"], f["charter_changed"], f["ready"] = r.ContextChanged, v.CharterChanged, flags.Ready
		f["execution_id"], f["busy"] = r.Execution, r.Busy
		if r.Assigned {
			f["owner"] = "caller"
		} else {
			b.Gaps = append(b.Gaps, "Owner unknown. No assignment to caller confirmed.")
		}
		if r.ContextChanged || v.CharterChanged {
			b.Gaps = append(b.Gaps, "Requirements changed. Stop and review.")
		}
		if r.Version <= 0 || t.Version <= 0 || r.State == "" {
			b.Gaps = append(b.Gaps, "Incomplete state or version.")
		}
		if flags.Ready == nil || !*flags.Ready || r.Busy || r.State == "blocked" {
			b.Gaps = append(b.Gaps, "Check blockers and execution in context.")
		}
		refs := []summaryFields{}
		add := func(kind string, id uuid.UUID, version int64) {
			refs = append(refs, summaryFields{"kind": kind, "id": id, "version": version})
		}
		if v.Instruction != nil {
			add("instruction", v.Instruction.ID, v.Instruction.Revision)
		} else {
			b.Gaps = append(b.Gaps, "No instruction reference.")
		}
		for _, p := range v.Specs {
			add("spec", p.ID, p.Revision)
		}
		for _, p := range v.Ancestors {
			add("ancestor", p.ID, p.Version)
		}
		for _, p := range v.Principles {
			add("principle", p.ID, p.Revision)
		}
		f["requirements"] = refs
		f["dependencies"] = v.Dependencies
		b.Reported = b.text("latest_progress", r.LatestProgress)
		b.Next = "Resolve any missing requirements and confirm ownership before acting."
		if r.State == "backlog" {
			b.Next = "Backlog. Check scheduling and ownership restrictions before any transition. Do not start from backlog."
		}
	}
	if intent != "" {
		if err := b.addFoundations(who, call, intent, description); err != nil {
			return zero, err
		}
		if intent == "clarify" {
			if err := b.clarify(who, call); err != nil {
				return zero, err
			}
		}
	}
	return b, nil
}
