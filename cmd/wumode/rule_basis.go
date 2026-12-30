package main

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
)

type ruleBasis struct {
	Version int
	Project uuid.UUID `json:"project_id"`
	Status  string
	Sources []struct {
		ruleRef
		SHA  string `json:"sha256"`
		Body string
	}
	Conflicts []struct {
		Decision, Scope string
		Sources         []int
	}
	Overrides []struct {
		Decision, Scope, Reason string
		Local                   int `json:"local_source"`
		Default                 int `json:"default_source"`
	}
}

// Only Hub publications are policy. Resolve fixed adoptions independently
// of keyword search. Preserve the separate checked Memory charter path.
func (v *packView) applyBasis(req packRequest, in *pack.Input) error {
	b := v.Rules
	if b == nil {
		return pack.Fail("required_unavailable")
	}
	if b.Version != 1 || b.Project != v.Ticket.Project || b.Sources == nil {
		return errDenied
	}
	unavailable := pack.Fail("source_changed")
	excluded := !req.Shared && !req.AutoCharter
	matched := make([]bool, len(v.Principles))
	seen := map[string]bool{}
	for _, s := range b.Sources {
		key := fmt.Sprintf("%s/%s/%d", s.Source, s.ID, s.Revision)
		if seen[key] || !s.validScope() || s.Source == uuid.Nil || s.ID == uuid.Nil || s.Revision < 1 || !validChunk.MatchString(s.SHA) {
			return unavailable
		}
		seen[key] = true
		if s.Kind == "spec" || s.Kind == "instruction" {
			if s.Source != b.Project {
				return errDenied
			}
			docs := v.Specs
			if s.Kind == "instruction" {
				if v.Instruction == nil {
					return unavailable
				}
				docs = []packDocument{*v.Instruction}
			}
			if !slices.ContainsFunc(docs, func(d packDocument) bool { return d.ID == s.ID && d.Revision == s.Revision && d.SHA == s.SHA }) {
				return unavailable
			}
			if len(s.Spaces) == 0 && !s.Fixed {
				continue
			}
		} else if s.Kind != "charter.local" && s.Kind != "charter.inherited" {
			return unavailable
		}
		if !s.Fixed && len(s.Spaces) == 0 {
			return unavailable
		}
		body := s.Body
		shared := false
		for _, space := range s.Spaces {
			found := false
			for i, p := range v.Principles {
				if p.Space == space && p.ID == s.ID && p.Revision == s.Revision && p.Digest == s.SHA && p.Source == s.Source {
					body = p.Body
					matched[i] = true
					found = true
				}
			}
			if !found {
				return unavailable
			}
			shared = shared || acceptedCharterSpace(space)
		}
		if excluded {
			gap(in, "requirements", "restricted")
			continue
		}
		if shared {
			continue
		} // readPrinciples verifies live membership and content
		if body == "" || fmt.Sprintf("%x", sha256.Sum256([]byte(body))) != s.SHA {
			return unavailable
		}
		text := fmt.Sprintf("已采用的宪章 · 第 %d 版", s.Revision)
		if req.Mode == "full" {
			if privateLine.MatchString(body) {
				return pack.Fail("required_unavailable")
			}
			text = safePackLinks(body)
		}
		id := "adopted/" + key
		in.Basis.PublicationVersions[id] = s.Revision
		in.Blocks = append(in.Blocks, pack.Block{ID: id, Kind: "charter", Text: text, Authority: "policy", Required: true, Refs: []pack.SourceRef{{Source: "hub", ObjectID: s.ID.String(), Version: fmt.Sprint(s.Revision), Locator: id}}})
	}
	if slices.Contains(matched, false) {
		return unavailable
	}
	original := v.Principles
	v.Principles = nil
	for _, p := range original {
		if acceptedCharterSpace(p.Space) {
			v.Principles = append(v.Principles, p)
		}
	}
	if excluded {
		return nil
	}
	if b.Status == "incomplete" {
		gap(in, "requirements", "review_required")
	}
	for i, c := range b.Conflicts {
		if !packLabel.MatchString(c.Scope) || !packLabel.MatchString(c.Decision) || len(c.Sources) < 2 {
			return unavailable
		}
		block := pack.Block{ID: fmt.Sprintf("rule-review/%d", i), Kind: "reference", Authority: "verified", Required: true, Text: "仅在相关操作前核对冲突 · " + c.Scope + " / " + c.Decision}
		for _, index := range c.Sources {
			if index < 0 || index >= len(b.Sources) {
				return unavailable
			}
			s := b.Sources[index]
			block.Refs = append(block.Refs, pack.SourceRef{Source: "hub", ObjectID: s.ID.String(), Version: fmt.Sprint(s.Revision), Locator: block.ID})
		}
		in.Blocks = append(in.Blocks, block)
	}
	for i, o := range b.Overrides {
		if o.Local < 0 || o.Local >= len(b.Sources) || o.Default < 0 || o.Default >= len(b.Sources) || !packLabel.MatchString(o.Scope) || !packLabel.MatchString(o.Decision) || strings.TrimSpace(o.Reason) == "" {
			return unavailable
		}
		text := "项目例外 · " + o.Scope + " / " + o.Decision
		if req.Mode == "full" {
			if privateLine.MatchString(o.Reason) {
				return pack.Fail("required_unavailable")
			}
			text += " · " + safePackLinks(o.Reason)
		}
		id := fmt.Sprintf("rule-override/%d", i)
		block := pack.Block{ID: id, Kind: "reference", Authority: "verified", Required: true, Text: text}
		for _, j := range []int{o.Default, o.Local} {
			s := b.Sources[j]
			block.Refs = append(block.Refs, pack.SourceRef{Source: "hub", ObjectID: s.ID.String(), Version: fmt.Sprint(s.Revision), Locator: id})
		}
		in.Blocks = append(in.Blocks, block)
	}
	return nil
}
