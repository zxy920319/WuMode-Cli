package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type reviewInput struct {
	ID, TicketID           uuid.UUID
	Version, Revision      int64
	Title, Body, RetroKind string
}

func parseReview(action string, raw []byte) (reviewInput, uuid.UUID, error) {
	var v reviewInput
	op := "workspace.retro"
	if action == "get" {
		op = "workspace.retro_get"
	}
	req, err := businessRequest([]string{op}, bytes.NewReader(raw))
	if err != nil {
		return v, uuid.Nil, err
	}
	var t struct {
		Input    json.RawMessage
		Decision *uuid.UUID
	}
	if json.Unmarshal(req.Task, &t) != nil || t.Decision != nil || json.Unmarshal(t.Input, &v) != nil {
		return v, uuid.Nil, invalid
	}
	fields, err := businessFields(t.Input)
	if err != nil {
		return v, uuid.Nil, err
	}
	for k := range fields {
		if k == "id" || k == "ticketid" || action == "get" && k == "revision" {
			continue
		}
		if action == "get" || (k != "version" && k != "title" && k != "body" && k != "retrokind") {
			return v, uuid.Nil, invalid
		}
	}
	if action == "get" {
		if (v.ID == uuid.Nil) == (v.TicketID == uuid.Nil) || req.Key != uuid.Nil || v.Revision < 0 {
			return v, uuid.Nil, invalid
		}
	} else if req.Key == uuid.Nil || v.ID == uuid.Nil || v.TicketID == uuid.Nil || strings.TrimSpace(v.Title) == "" || strings.TrimSpace(v.Body) == "" ||
		(v.RetroKind != "comparison" && v.RetroKind != "failure" && v.RetroKind != "success") ||
		!(action == "create" && v.Version == 0 || action == "revise" && v.Version > 0 && v.Version < 1<<63-1) {
		return v, uuid.Nil, fmt.Errorf("%w: review create/revise needs request_id, ID, TicketID, RetroKind, Title, Body and the expected Version", invalid)
	}
	return v, req.Key, nil
}

func reviewCommand(p profile, device uuid.UUID, args []string, in io.Reader, out io.Writer) error {
	if len(args) != 1 || in == nil {
		return invalid
	}
	limit := remote.RequestLimit("manage")
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return invalid
	}
	if args[0] == "corrections" {
		return correctionReview(p, device, raw, out)
	}
	v, key, err := parseReview(args[0], raw)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err = queryCapabilities(p, device, &buf); err != nil {
		return err
	}
	var caps capabilityResult
	if json.Unmarshal(buf.Bytes(), &caps) != nil {
		return invalid
	}
	for _, name := range []string{"workspace.retro_get", "workspace.retro"} {
		if name == "workspace.retro" && key == uuid.Nil {
			continue
		}
		op := caps.Context.Operations[name]
		if op.Target != "project" || (op.Status != "conditional" && op.Status != "available") {
			return fmt.Errorf("review unavailable: check Hub support and business access for %s", name)
		}
	}
	get := []string{"workspace.retro_get"}
	if key == uuid.Nil {
		return businessCommand(p, caps.Device, get, bytes.NewReader(raw), out)
	}
	// Fetch the exact revision, even if a concurrent edit has already advanced it.
	buf.Reset()
	if err = businessCommand(p, caps.Device, []string{"workspace.retro"}, bytes.NewReader(raw), &buf); err != nil {
		return err
	}
	incomplete := fmt.Errorf("review %s@%d unconfirmed. Reconcile with review get and original request_id %s", v.ID, v.Version+1, key)
	var receipt struct {
		Session uuid.UUID `json:"session_id"`
		Context struct {
			OK bool
			ID uuid.UUID
		}
	}
	if json.Unmarshal(buf.Bytes(), &receipt) != nil || !receipt.Context.OK || receipt.Context.ID != v.ID || receipt.Session != caps.Session {
		return incomplete
	}
	query, _ := json.Marshal(map[string]any{"input": map[string]any{"ID": v.ID, "Revision": v.Version + 1}})
	buf.Reset()
	if err = businessCommand(p, caps.Device, get, bytes.NewReader(query), &buf); err != nil {
		return fmt.Errorf("%w: %v", incomplete, err)
	}
	var reply struct {
		Session uuid.UUID       `json:"session_id"`
		Device  uuid.UUID       `json:"device_id"`
		Context json.RawMessage `json:"context"`
		Key     uuid.UUID       `json:"request_id"`
	}
	var detail struct {
		ID       uuid.UUID
		Revision int64
		Report   struct {
			Ticket            uuid.UUID `json:"ticket_id"`
			Title, Body, Kind string
		}
	}
	if json.Unmarshal(buf.Bytes(), &reply) != nil || reply.Session != caps.Session || json.Unmarshal(reply.Context, &detail) != nil || detail.ID != v.ID || detail.Revision != v.Version+1 || detail.Report.Ticket != v.TicketID || detail.Report.Kind != v.RetroKind || detail.Report.Title != v.Title || detail.Report.Body != v.Body {
		return incomplete
	}
	reply.Key = key
	return json.NewEncoder(out).Encode(reply)
}
