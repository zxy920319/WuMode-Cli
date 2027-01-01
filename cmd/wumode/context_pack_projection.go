package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type packDefinition struct {
	Goal, Description string
	Scope             []string
	Exclusions        []string    `json:"out_of_scope"`
	Specs             []uuid.UUID `json:"spec_ids"`
	Dependencies      []uuid.UUID `json:"depends_on_ids"`
	Acceptance        []struct {
		ID, Text string
		Required bool
	}
}
type packView struct {
	Rules  *ruleBasis `json:"rule_basis,omitempty"`
	Ideas  *ideaPage  `json:"idea_background"`
	Ticket struct {
		Tags       json.RawMessage `json:"tags"`
		Type       string          `json:"type"`
		ID         uuid.UUID
		Project    uuid.UUID `json:"project_id"`
		Version    int64     `json:"task_version"`
		Parent     uuid.UUID `json:"board_parent"`
		Title      string
		Target     string `json:"target_branch"`
		Definition packDefinition
	}
	Inherited   string `json:"inherited_target"`
	Instruction *packDocument
	Specs       []packDocument
	Ancestors   []struct {
		ID         uuid.UUID `json:"ticket_id"`
		Version    int64     `json:"task_version"`
		Definition packDefinition
	}
	Dependencies []struct {
		ID      uuid.UUID `json:"ticket_id"`
		State   string
		Result  string `json:"result_commit"`
		Summary string `json:"summary"`
	}
	Principles []struct {
		Source   uuid.UUID `json:"source_project"`
		Space    string    `json:"space_id"`
		Body     string    `json:"body"`
		ID       uuid.UUID `json:"document_id"`
		Revision int64
		Digest   string `json:"body_sha256"`
	} `json:"space_principles"`
	CharterChanged bool `json:"charter_changed_since_start"`
}

// Compare the projection, not unrelated session details or timestamps.
func (v packView) signature() [32]byte {
	raw, _ := json.Marshal(v)
	return sha256.Sum256(raw)
}

var packURL = regexp.MustCompile(`(?i)https?://\S+`)

// Keep punctuation and adjacent instructions outside the link. Expansion
// is an explicit, authorized operation, never a click in the package.
var inlinePackLink = regexp.MustCompile(`(?i)https?://[^\s<>"，。；、！？）\])]+`)

func safePackLinks(text string) string { return inlinePackLink.ReplaceAllString(text, "[链接]") }

// Drop the entire line when a secret or machine-specific locator could
// extend across spaces. Only redact URLs inline in otherwise public prose.
var privateLine = regexp.MustCompile(`(?im)^.*(?:\b[a-z]:[\\/]|\\\\|/(?:home|Users|root)/|Bearer\s+|(?:password|token|secret|api[_-]?key|native_id|session_id|device_id)["']?\s*[:=]|-----BEGIN [^\r\n]*PRIVATE KEY).*$`)
var packLabel = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,100}$`)

func (v packView) project(in *pack.Input, r remote.Response, pages PublicationReader) error {
	return v.projectMode(in, r, pages, packRequest{})
}

func (v packView) projectMode(in *pack.Input, r remote.Response, pages PublicationReader, req packRequest) error {
	full := req.Mode == "full"
	t := v.Ticket
	if t.Version <= 0 || strings.TrimSpace(t.Title) == "" {
		return pack.Fail("required_unavailable")
	}
	in.Basis.PublicationVersions = map[string]int64{}
	if full {
		var tags []string
		if len(t.Tags) > 0 && json.Unmarshal(t.Tags, &tags) != nil {
			// Don't infer a narrow scope from an unfamiliar classification.
			in.UnclearLabels = true
		} else {
			in.Labels = append(tags, t.Type)
		}
	}
	gap := func(k, reason string) { in.Missing = append(in.Missing, pack.Gap{Kind: k, Reason: reason}) }
	add := func(id, kind, text, authority, object, version string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		safe := privateLine.ReplaceAllString(text, "[已隐藏]")
		if safe != text {
			gap(id, "redacted")
		}
		safe = safePackLinks(safe)
		in.Blocks = append(in.Blocks, pack.Block{ID: id, Kind: kind, Required: true, Rank: len(in.Blocks),
			Text: safe, Authority: authority, Refs: []pack.SourceRef{{Source: "hub", ObjectID: object, Version: version, Locator: id}}})
	}
	version := strconv.FormatInt(t.Version, 10)
	add("ticket", "ticket", r.TicketKey+" · "+t.Title, "requirement", t.ID.String(), version)
	add("status", "status", "工单状态 "+r.State, "verified", t.ID.String(), fmt.Sprint(r.Version))
	// Hub compares the charter to the immutable execution start even after
	// snapshot acknowledgement. Keep that warning on every read. Only an
	// owned, current work review may display the refreshed material.
	if r.ContextChanged {
		gap("requirements", "review_required")
	} else if v.CharterChanged {
		if !full || !req.reviewCharter || r.State != "in_progress" || !r.Assigned || r.Execution == nil || *r.Execution == uuid.Nil {
			gap("requirements", "review_required")
		} else {
			in.UnclearLabels = true
			add("review/charter", "reference", "宪章自开工后有变，仅供复核。对照验收记录影响，保留人工验收，冲突处暂停。", "verified", t.ID.String(), version)
		}
	}
	definition := func(prefix string, d packDefinition, id uuid.UUID, version string) error {
		put := func(key, kind, text string) { add(prefix+key, kind, text, "requirement", id.String(), version) }
		if prefix == "" && strings.TrimSpace(d.Goal) == "" {
			// A legacy title is a reading aid, never an approved goal.
			add("goal", "goal", "未填写独立目标，以下仅为标题线索："+t.Title, "background", id.String(), version)
			in.Blocks[len(in.Blocks)-1].Refs[0].Locator = "ticket/title"
		} else {
			put("goal", "goal", d.Goal)
		}
		put("scope", "scope", strings.Join(d.Scope, " · "))
		put("excluded", "out_of_scope", strings.Join(d.Exclusions, " · "))
		put("description", "description", d.Description)
		if len(d.Acceptance) == 0 {
			gap(prefix+"acceptance", "not_recorded")
		}
		for _, ac := range d.Acceptance {
			if !packLabel.MatchString(ac.ID) || strings.TrimSpace(ac.Text) == "" {
				return pack.Fail("required_unavailable")
			}
			label := "必需 · "
			if !ac.Required {
				label = "可选 · "
			}
			put("ac/"+ac.ID, "acceptance", label+ac.Text)
		}
		return nil
	}
	if err := definition("", t.Definition, t.ID, version); err != nil {
		return err
	}
	target := t.Target
	if target == "" {
		target = v.Inherited
	}
	if target != "" {
		add("target", "branch", "目标分支 "+target, "requirement", t.ID.String(), version)
	}
	parentFound := t.Parent == uuid.Nil
	for _, a := range v.Ancestors {
		if a.ID == uuid.Nil || a.Version < 1 {
			return pack.Fail("required_unavailable")
		}
		if t.Parent == a.ID {
			parentFound = true
		}
		if err := definition("ancestor/"+a.ID.String()+"/", a.Definition, a.ID, fmt.Sprint(a.Version)); err != nil {
			return err
		}
	}
	if !parentFound {
		gap("ancestor", "missing_reference")
	}
	deps := map[uuid.UUID]bool{}
	for _, d := range v.Dependencies {
		if d.ID == uuid.Nil || d.State == "" {
			return pack.Fail("required_unavailable")
		}
		deps[d.ID] = true
		label := d.ID.String()
		if key := r.RelatedKeys[label]; ticketKeyPattern.MatchString(key) {
			label = key
		}
		key := "dependency/" + d.ID.String()
		add(key, "dependency", label+" · 依赖状态 "+d.State, "verified", d.ID.String(), r.Snapshot.String())
		if d.State == "done" {
			add(key+"/summary", "dependency", d.Summary, "reported", d.ID.String(), r.Snapshot.String())
			if d.Result != "" {
				add(key+"/commit", "dependency", "结果提交 "+d.Result, "verified", d.ID.String(), r.Snapshot.String())
			}
		}
	}
	for _, id := range t.Definition.Dependencies {
		if !deps[id] {
			gap("dependency", "missing_reference")
		}
	}

	left := remote.ResponseLimit
	doc := func(kind string, d packDocument) error {
		var body *strings.Builder
		if full {
			body = &strings.Builder{}
		}
		if err := verifyDocument(pages, t.ID, *r.Snapshot, d, &left, body); err != nil {
			return err
		}
		key := kind + "/" + d.ID.String()
		in.Basis.PublicationVersions[key] = d.Revision
		text := fmt.Sprintf("已核对第 %d 版摘要，预览仅列引用", d.Revision)
		if full {
			text = body.String()
			if strings.TrimSpace(text) == "" {
				return pack.Fail("publication_invalid")
			}
		}
		add(key, kind, text, "policy", d.ID.String(), fmt.Sprint(d.Revision))
		return nil
	}
	if v.Instruction == nil {
		gap("instruction", "not_recorded")
	} else if err := doc("instruction", *v.Instruction); err != nil {
		return err
	}
	if v.Specs == nil {
		gap("specs", "not_returned")
	}
	seen := map[uuid.UUID]bool{}
	for _, d := range v.Specs {
		if seen[d.ID] {
			return pack.Fail("publication_invalid")
		}
		seen[d.ID] = true
		if err := doc("spec", d); err != nil {
			return err
		}
	}
	for _, id := range t.Definition.Specs {
		if !seen[id] {
			gap("spec", "missing_reference")
		}
	}
	for _, p := range v.Principles {
		if !acceptedCharterSpace(p.Space) {
			continue
		}
		if p.ID == uuid.Nil || p.Revision <= 0 {
			gap("charter", "invalid_reference")
			continue
		}
		add("charter/"+p.ID.String(), "reference", "共享要求入口，未读取 Memory 正文", "background", p.ID.String(), fmt.Sprint(p.Revision))
		gap("charter", "not_loaded")
	}
	if t.Definition.Specs == nil {
		gap("spec_ids", "not_returned")
	}
	if v.Dependencies == nil {
		gap("dependencies", "not_returned")
	}
	if v.Ancestors == nil {
		gap("ancestors", "not_returned")
	}
	add("limits", "limits", "未读取独立验收证据，无已验证进展可展示。下一步请按当前权限查阅完整要求、依赖与证据。", "suggestion", t.ID.String(), r.Snapshot.String())
	return nil
}
