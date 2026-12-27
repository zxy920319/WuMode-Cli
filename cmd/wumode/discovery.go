package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type moveNotice struct {
	Source  string    `json:"source"`
	Request uuid.UUID `json:"request_id"`
	Until   time.Time `json:"until,omitempty"`
	Origins []string  `json:"origins"`
}

func validateNotice(raw json.RawMessage, origin string, id uuid.UUID) (*moveNotice, error) {
	var ctx struct {
		Notice *moveNotice `json:"move_notice"`
	}
	fail := errors.New("invalid or expired Hub notice; use manual relocation")
	if json.Unmarshal(raw, &ctx) != nil {
		return nil, fail
	}
	n := ctx.Notice
	if n == nil {
		return nil, nil
	}
	if n.Source != origin || n.Request != id || id == uuid.Nil || len(n.Origins) > 5 || len(n.Origins) > 0 && !n.Until.After(time.Now()) {
		return nil, fail
	}
	seen := map[string]bool{strings.ToLower(origin): true}
	for _, candidate := range n.Origins {
		key := strings.ToLower(candidate)
		if !validOrigin(candidate) || seen[key] || len(candidate) > 300 {
			return nil, fail
		}
		seen[key] = true
	}
	return n, nil
}

// Authenticate only at the configured origin, after proving continuity.
// Announcements are displayed to the caller, never followed.
func (p profile) readMoveNotice(device uuid.UUID) (remote.Response, error) {
	var empty remote.Response
	client, err := verifyCandidate(p)
	if err != nil {
		return empty, err
	}
	id := uuid.New()
	r, err := p.callWithClient(client, "status", remote.Request{Kind: "move_candidates", Key: id})
	if err != nil {
		return empty, err
	}
	if _, err = checkedAnchor(p, device, r); err != nil {
		return empty, err
	}
	if _, err = validateNotice(r.Context, p.Origin, id); err != nil {
		return empty, err
	}
	return r, nil
}
func (p profile) discover(device uuid.UUID, args []string, w io.Writer) error {
	if p.Anchor == nil {
		return errTrust
	}
	if len(args) == 0 {
		r, e := p.readMoveNotice(device)
		if e != nil {
			return e
		}
		var data struct {
			Notice *moveNotice `json:"move_notice"`
		}
		if json.Unmarshal(r.Context, &data) != nil || data.Notice == nil {
			return errors.New("no discovery support; use manual relocation")
		}
		return json.NewEncoder(w).Encode(map[string]any{"source": data.Notice.Source, "candidates": data.Notice.Origins, "until": data.Notice.Until, "changed": false, "next": "select one origin and preview hub relocate"})
	}
	if len(args) > 5 {
		return invalid
	}
	for _, origin := range args {
		if !validOrigin(origin) || len(origin) > 300 {
			return invalid
		}
	}
	results := []map[string]any{}
	for _, origin := range args {
		candidate := p
		candidate.Origin = origin
		_, err := verifyCandidate(candidate)
		state := "verified_identity"
		if err != nil {
			state = "unavailable"
			if errors.Is(err, errTrust) {
				state = "unverified"
			}
		}
		results = append(results, map[string]any{"origin": origin, "state": state})
	}
	return json.NewEncoder(w).Encode(map[string]any{"source": "manual", "results": results, "changed": false, "next": "use hub relocate to verify the current grant and preview"})
}
