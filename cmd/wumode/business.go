package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

var businessName = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-zA-Z][a-zA-Z0-9_-]*)+$`)

// Reject ambiguous envelope or input keys before a versioned decision is
// requested. Keep numbers in their original representation, including int64.
func businessFields(raw []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if first, err := dec.Token(); err != nil || first != json.Delim('{') {
		return nil, invalid
	}
	fields := map[string]json.RawMessage{}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return nil, invalid
		}
		name = strings.ToLower(name)
		var v json.RawMessage
		if fields[name] != nil || dec.Decode(&v) != nil {
			return nil, invalid
		}
		fields[name] = v
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return nil, invalid
	}
	return fields, nil
}

// The live Hub catalog determines supported operations, write requirements
// and which inputs require an owner decision. Never mint a key on a retry.
func businessRequest(args []string, in io.Reader) (remote.Request, error) {
	var req remote.Request
	check := len(args) == 2 && args[1] == "--check"
	if (len(args) != 1 && !check) || !businessName.MatchString(args[0]) {
		return req, fmt.Errorf("%w: use business <operation> from capabilities", invalid)
	}
	if f, ok := in.(*os.File); ok {
		if info, e := f.Stat(); e == nil && info.Mode()&os.ModeCharDevice != 0 {
			in = nil
		}
	}
	if in == nil {
		in = strings.NewReader("")
	}
	limit := remote.RequestLimit("manage")
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return req, invalid
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	fields, err := businessFields(raw)
	if err != nil {
		return req, err
	}
	task := struct {
		Operation     string          `json:"operation"`
		Input         json.RawMessage `json:"input"`
		Decision      *uuid.UUID      `json:"decision,omitempty"`
		CheckDecision *uuid.UUID      `json:"check_decision,omitempty"`
	}{Operation: args[0], Input: json.RawMessage("{}")}
	for k, v := range fields {
		switch k {
		case "input":
			task.Input = v
		case "request_id", "decision":
			var id uuid.UUID
			if json.Unmarshal(v, &id) != nil || id == uuid.Nil {
				return req, invalid
			}
			if k == "request_id" {
				req.Key = id
			} else {
				task.Decision = &id
			}
		default:
			return req, fmt.Errorf("%w: pass only input, request_id and decision on stdin", invalid)
		}
	}
	if task.Decision != nil && req.Key == uuid.Nil {
		return req, fmt.Errorf("%w: use the original request_id with decision", invalid)
	}
	if check {
		if task.Decision == nil {
			return req, fmt.Errorf("%w: --check needs the original request_id, input and decision reference", invalid)
		}
		// Never send the execution field on a lookup. Older Hubs reject
		// unknown task fields and must not be retried as a normal write.
		task.CheckDecision, task.Decision = task.Decision, nil
	}
	input, err := businessFields(task.Input)
	if err != nil {
		return req, err
	}
	switch task.Operation {
	case "board.stream":
		if len(input) != 0 {
			return req, fmt.Errorf("%w: board.stream takes no filters. Compare row_version per ticket", invalid)
		}
	case "assistant.answerDevelopment", "assistant.controlDevelopment", "assistant.cancelDevelopment":
		var dispatch uuid.UUID
		if json.Unmarshal(input["requestid"], &dispatch) != nil || dispatch == uuid.Nil || req.Key == uuid.Nil || dispatch == req.Key {
			return req, fmt.Errorf("%w: input.RequestID must identify the original dispatch. Supply a separate request_id for the write", invalid)
		}
	}
	for name, value := range input {
		switch strings.ReplaceAll(name, "_", "") {
		case "project":
			// Calendar rows select personal vs project placement by boolean.
			if strings.HasPrefix(task.Operation, "calendar.personal.") && (string(value) == "true" || string(value) == "false") {
				continue
			}
			return req, invalid
		case "actor", "actorid", "projectid", "native", "workspaceid", "sessionid", "owner", "approve", "confirmdevelopment":
			return req, invalid
		}
	}
	req.Kind = "business"
	req.Task, err = json.Marshal(task)
	return req, err
}

func businessCommand(p profile, device uuid.UUID, args []string, in io.Reader, out io.Writer) error {
	req, err := businessRequest(args, in)
	if err != nil {
		return err
	}
	check := len(args) == 2
	result, err := p.call("manage", req)
	if check && err != nil {
		switch err {
		case coreHTTPError(400), coreHTTPError(404), coreHTTPError(426), errCoreVersion:
			return fmt.Errorf("%w: check Hub support and input for --check. Never fall back to a write", err)
		case coreHTTPError(401), errCredentialInactive:
			return fmt.Errorf("%w: stop. Verify this registration in Hub. Do not retry under another identity", err)
		case coreHTTPError(403):
			return fmt.Errorf("%w: stop. Return to the original session, device and project to check the unchanged request. Do not switch identities", err)
		default:
			return fmt.Errorf("%w: decision unknown. Retry only --check in the original session", err)
		}
	}
	switch err {
	case nil:
	case coreHTTPError(400):
		return fmt.Errorf("%w: check capabilities and input. Only writes take a request_id. Use decision only after owner approval", err)
	case coreHTTPError(401), coreHTTPError(403), errCredentialInactive:
		if fields, _ := businessFields(req.Task); fields["decision"] != nil {
			return fmt.Errorf("%w: stop. Check the original request with --check in its original session and project if still authorized. Do not switch identities", err)
		}
		return fmt.Errorf("%w: stop. Verify this device, project, business access and any required owner decision. Do not switch identities", err)
	case coreHTTPError(404), coreHTTPError(409), coreHTTPError(422):
		return fmt.Errorf("%w: reread the target and current version. Compare the original input, request_id and decision before retrying", err)
	default:
		if req.Key != uuid.Nil {
			if fields, _ := businessFields(req.Task); fields["decision"] != nil {
				return fmt.Errorf("%w: outcome unknown. Use --check first in the original session with request_id %s, input and decision. Do not create another request", err, req.Key)
			}
			return fmt.Errorf("%w: reconcile the write with the original session, input, request_id %s and decision if supplied", err, req.Key)
		}
		return err
	}
	if device != uuid.Nil && result.Device != device || len(result.Context) == 0 {
		return errors.New("invalid business response. Verify the device and reconcile any write with its original request_id")
	}
	reply := struct {
		Session   uuid.UUID       `json:"session_id"`
		Device    uuid.UUID       `json:"device_id"`
		Context   json.RawMessage `json:"context"`
		RequestID string          `json:"request_id,omitempty"`
		Next      string          `json:"next,omitempty"`
	}{Session: result.Session, Device: result.Device, Context: result.Context}
	if req.Key != uuid.Nil {
		reply.RequestID = req.Key.String()
		reply.Next, err = businessDecisionNext(result.Context, p.Project, req.Task)
		if err != nil {
			return err
		}
		if check && reply.Next == "" {
			return errors.New("missing decision status. Do not submit a write")
		}
	}
	return json.NewEncoder(out).Encode(reply)
}

// A decision is a reference, never proof of approval. No redirects, polling
// or owner requests. Preserve context.input (including versions) verbatim.
func businessDecisionNext(raw json.RawMessage, project uuid.UUID, task json.RawMessage) (string, error) {
	var d struct {
		Decision  uuid.UUID
		Project   uuid.UUID
		Operation string
		Input     json.RawMessage
		Expires   time.Time
		State     string
		OwnerPath string `json:"owner_path"`
	}
	if len(raw) == 0 || raw[0] != '{' {
		return "", nil
	}
	bad := errors.New("invalid business decision. Reconcile with the original request_id before continuing")
	// Do not interpret normal product receipts as owner decisions.
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return "", bad
	}
	if fields["decision"] == nil && fields["owner_path"] == nil {
		return "", nil
	}
	var sent struct {
		Operation     string
		Input         json.RawMessage
		CheckDecision *uuid.UUID `json:"check_decision"`
	}
	if json.Unmarshal(task, &sent) != nil || json.Unmarshal(raw, &d) != nil || d.Decision == uuid.Nil ||
		(sent.CheckDecision != nil && *sent.CheckDecision != d.Decision) ||
		d.Project != project || d.Operation != sent.Operation || d.Expires.IsZero() ||
		d.OwnerPath != "/owner/#decision="+d.Decision.String() || !sameBusinessInput(sent.Input, d.Input) {
		return "", bad
	}
	switch d.State {
	case "pending":
		return "Await owner review at context.owner_path on the selected Hub. In the original session use business " + d.Operation + " --check with the original request_id, input and context.decision as decision before context.expires.", nil
	case "approved":
		return "Approved, not yet applied. Verify the original registration, project and target version. Only in the original session submit the unchanged request with context.decision as decision without --check before expiry.", nil
	case "cancelled", "expired":
		return "Stop. Decision " + d.State + ". Do not replay or create a replacement automatically.", nil
	case "applied":
		return "Already applied. Verify the target. For a lost receipt use the original approved request including decision.", nil
	default:
		return "", bad
	}
}

// Hub JSONB may reorder object keys. Preserve precision for large versions.
func sameBusinessInput(a, b json.RawMessage) bool {
	var left, right any
	decode := func(raw json.RawMessage, v *any) error {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		return dec.Decode(v)
	}
	return decode(a, &left) == nil && decode(b, &right) == nil && reflect.DeepEqual(left, right)
}
