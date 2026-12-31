package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

var businessName = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-zA-Z][a-zA-Z0-9_-]*)+$`)

// Reject ambiguous input keys and preserve int64 values exactly.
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

// The Hub catalogs operations and validates the write key. Never mint a key on a retry.
func businessRequest(args []string, in io.Reader) (remote.Request, error) {
	var req remote.Request
	if len(args) != 1 || !businessName.MatchString(args[0]) {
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
		Operation string          `json:"operation"`
		Input     json.RawMessage `json:"input"`
	}{Operation: args[0], Input: json.RawMessage("{}")}
	for k, v := range fields {
		switch k {
		case "input":
			task.Input = v
		case "request_id":
			var id uuid.UUID
			if json.Unmarshal(v, &id) != nil || id == uuid.Nil {
				return req, invalid
			}
			req.Key = id
		default:
			return req, fmt.Errorf("%w: pass only input and request_id on stdin", invalid)
		}
	}
	input, err := businessFields(task.Input)
	if err != nil {
		return req, err
	}
	switch task.Operation {
	case "assistant.review", "assistant.develop":
		var mode string
		if json.Unmarshal(input["context_mode"], &mode) != nil ||
			(mode != "snapshot" && mode != "normal" && mode != "native" && !(mode == "clean" && task.Operation == "assistant.review")) {
			return req, fmt.Errorf("%w: specify context_mode for this review or development request", invalid)
		}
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
	result, err := p.call("manage", req)
	switch err {
	case nil:
	case coreHTTPError(400):
		return fmt.Errorf("%w: check capabilities and input. Only writes take a request_id", err)
	case coreHTTPError(401), coreHTTPError(403), errCredentialInactive:
		return fmt.Errorf("%w: stop. Verify this device, project and business access. Do not switch identities", err)
	case coreHTTPError(404), coreHTTPError(409), coreHTTPError(422):
		return fmt.Errorf("%w: reread the target and current version before retrying", err)
	default:
		if req.Key != uuid.Nil {
			return fmt.Errorf("%w: reconcile the write with the original session, input and request_id %s", err, req.Key)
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
	}{Session: result.Session, Device: result.Device, Context: result.Context}
	if req.Key != uuid.Nil {
		reply.RequestID = req.Key.String()
		// A pending decision is not a write receipt. Never follow links or replay a write.
		var fields map[string]json.RawMessage
		if json.Unmarshal(result.Context, &fields) == nil && (fields["owner_path"] != nil || fields["decision"] != nil) {
			return errors.New("incompatible Hub response. Update Hub and verify the target before continuing")
		}
	}
	return json.NewEncoder(out).Encode(reply)
}
