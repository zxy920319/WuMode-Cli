package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type draftAnswer struct {
	Text   string `json:"text"`
	State  string `json:"state"`
	Source string `json:"source"`
}
type draftView struct {
	Project uuid.UUID              `json:"project_id"`
	Version int64                  `json:"version"`
	Items   map[string]draftAnswer `json:"items"`
	Locked  []string               `json:"locked"`
	Request *uuid.UUID             `json:"request,omitempty"`
}

var draftKeys = []string{"boundary", "tradeoff", "outcome", "audience", "mission", "verification", "review"}

func validAnswer(k string, v draftAnswer) bool {
	if !slices.Contains(draftKeys, k) || len([]rune(v.Text)) > 800 || strings.ContainsRune(v.Text, 0) {
		return false
	}
	if v.Source == "suggestion" {
		return v.State == "pending"
	}
	return v.Source == "manual" && (v.State == "accept" && strings.TrimSpace(v.Text) != "" || v.State == "pending" || v.State == "defer" || v.State == "ignore")
}

func fetchDraft(w readerIdentity, call packCall) (draftView, error) {
	var d draftView
	if w.Draft != "available" {
		return d, errDenied
	}
	r, err := call("manage", remote.Request{Kind: "foundation_draft"})
	if err != nil {
		return d, err
	}
	if r.Device != w.Device || r.Session != w.Session || json.Unmarshal(r.Context, &d) != nil || d.Project != w.Project || d.Version < 0 || d.Items == nil || d.Locked == nil || d.Version == 0 && (len(d.Items)+len(d.Locked) > 0 || d.Request != nil) {
		return draftView{}, errDenied
	}
	for k, v := range d.Items {
		if !validAnswer(k, v) || slices.Contains(d.Locked, k) {
			return draftView{}, errDenied
		}
	}
	for _, k := range d.Locked {
		if !slices.Contains(draftKeys, k) {
			return draftView{}, errDenied
		}
	}
	return d, nil
}

func draftFailure(err error) string {
	switch {
	case errors.Is(err, coreHTTPError(404)):
		return "not_found"
	case errors.Is(err, coreHTTPError(409)):
		return "conflict"
	case errors.Is(err, coreHTTPError(403)), errors.Is(err, coreHTTPError(401)), errors.Is(err, errDenied):
		return "denied"
	default:
		return "unavailable"
	}
}

// Missing fields are candidates, never a questionnaire. Only the foreground
// agent can decide which answers are already present in the conversation.
func (b *briefResult) clarify(w readerIdentity, call packCall) error {
	f := b.Verified
	plan := summaryFields{"action": "review_sources", "draft_status": w.Draft}
	f["clarification"] = plan
	g, ok := f["guidance"].(summaryFields)
	if !ok {
		b.Next = "Use current project sources and the owner editor. Do not infer missing answers."
		return nil
	}
	if w.Draft != "available" {
		b.Next = "Use published sources. Check project access or continue in the owner editor. Do not re-interview."
		return nil
	}
	d, err := fetchDraft(w, call)
	if err != nil {
		if errors.Is(err, errDenied) {
			return errDenied
		}
		plan["draft_status"] = draftFailure(err)
		b.Next = "Recheck the project, access and latest version before resuming. Keep independent work moving."
		return nil
	}
	known := map[string]bool{}
	for _, k := range []string{"mission", "audience", "objective"} {
		if _, ok := f[k]; ok {
			if k == "objective" {
				k = "outcome"
			}
			known[k] = true
		}
	}
	for _, rule := range g["rules"].([]summaryFields) {
		known[rule["decision"].(string)] = true
	}
	var candidate string
	for _, k := range draftKeys {
		v, has := d.Items[k]
		if has && v.Text != "" {
			v.Text = b.text("draft."+k, v.Text)
			d.Items[k] = v
		}
		if candidate == "" && !known[k] && !slices.Contains(d.Locked, k) && (!has || v.State == "pending") {
			candidate = k
		}
	}
	plan["unpublished"] = d
	plan["can_patch"] = w.Patch == "available"
	plan["action"] = "continue"
	b.Next = "Use current sources. Do not repeat answered or deferred questions. Never execute from a draft."
	shared, hasShared := g["shared_charter"].(sharedRef)
	switch {
	case hasShared && shared.Status != "verified" && shared.Status != "unconfigured":
		plan["action"] = "review_sources"
		b.Next = "Recover the shared charter before relying on its rules. Do not re-interview."
	case g["status"] == "conflict":
		plan["action"] = "needs_input"
		plan["reason"] = "conflicting_rules"
		b.Next = "Check the conflicting references. Pause only the affected decision if still unresolved."
	case g["review_sources"] != nil || g["omitted_rules"] != nil:
		plan["action"] = "review_sources"
		b.Next = "Check the full published sources before treating any choice as open."
	case candidate != "":
		plan["action"] = "check_impact"
		plan["candidate"] = candidate
		b.Next = "See guide clarify. Ask only if this changes the plan and the current conversation has no answer. Otherwise continue."
	}
	return nil
}
