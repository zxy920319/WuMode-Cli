package main

import (
	"encoding/json"
	"io"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Old servers may treat unknown manage kinds as writes. Require a positive
// protocol signal before making the scoped read. Never treat missing data as
// evidence that an earlier requirement is obsolete.
func (p profile) requirements(device uuid.UUID, args []string, out io.Writer) error {
	if len(args) != 1 {
		return invalid
	}
	id, err := uuid.Parse(args[0])
	if err != nil || id == uuid.Nil || id.String() != args[0] {
		return invalid
	}
	live, err := p.call("status", remote.Request{})
	if err != nil {
		return err
	}
	var status struct {
		Project  uuid.UUID `json:"project_id"`
		Protocol int       `json:"requirement_protocol"`
	}
	if json.Unmarshal(live.Context, &status) != nil || status.Project != p.Project || device != uuid.Nil && live.Device != device {
		return invalid
	}
	if status.Protocol != 1 {
		return json.NewEncoder(out).Encode(map[string]string{"state": "unknown", "reason": "unsupported_requirement_protocol"})
	}
	r, err := p.call("manage", remote.Request{Kind: "requirement_view", Object: id})
	if err != nil {
		return err
	}
	var view struct {
		ID     uuid.UUID `json:"ticket_id"`
		Schema int       `json:"schema_version"`
	}
	if r.Session != live.Session || r.Device != live.Device || json.Unmarshal(r.Context, &view) != nil || view.ID != id || view.Schema != 1 {
		return invalid
	}
	return json.NewEncoder(out).Encode(r)
}
