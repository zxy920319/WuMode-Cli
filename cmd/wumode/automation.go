package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// automationRequest only packages the v1 envelope. The Hub is authoritative
// for identity, available operations, object versions and run state.
func automationRequest(args []string, in io.Reader) (remote.Request, error) {
	var request remote.Request
	if len(args) != 1 && len(args) != 2 || (args[0] == "admin") != (len(args) == 2) {
		return request, invalid
	}
	admin := args[0] == "admin"
	name := args[len(args)-1]
	if name == "" || strings.TrimSpace(name) != name {
		return request, invalid
	}
	const limit = 64 << 10
	fields := map[string]json.RawMessage{}
	if f, ok := in.(*os.File); ok {
		if info, e := f.Stat(); e == nil && info.Mode()&os.ModeCharDevice != 0 {
			in = strings.NewReader("")
		}
	}
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(raw) > limit {
		return request, invalid
	}
	if len(bytes.TrimSpace(raw)) != 0 && (json.Unmarshal(raw, &fields) != nil || fields == nil) {
		return request, invalid
	}
	for key := range fields {
		switch strings.ToLower(key) {
		case "action", "admin", "kind", "project_id", "native", "session_id", "actor_id", "device_id":
			return request, invalid
		case "request_id":
			if key != "request_id" || json.Unmarshal(fields[key], &request.Key) != nil || request.Key == uuid.Nil {
				return request, invalid
			}
			delete(fields, key)
		}
	}
	var payload any
	label, _ := json.Marshal(name)
	if admin {
		fields["kind"] = label
		payload = map[string]any{"action": "admin", "admin": fields}
	} else {
		fields["action"] = label
		payload = fields
	}
	request.Kind = "automation"
	request.Task, err = json.Marshal(payload)
	if err != nil || len(request.Task) > limit {
		return remote.Request{}, invalid
	}
	return request, nil
}

func automationCommand(p profile, args []string, in io.Reader, out io.Writer) error {
	req, err := automationRequest(args, in)
	if err != nil {
		return err
	}
	result, err := p.call("manage", req)
	switch err {
	case nil:
		return json.NewEncoder(out).Encode(result)
	case coreHTTPError(403):
		return fmt.Errorf("%w: automation access denied for this identity or target. Check capabilities and the selected project", err)
	case coreHTTPError(404):
		return fmt.Errorf("%w: automation target unavailable. Check the project, active revision or original run", err)
	case coreHTTPError(409):
		return fmt.Errorf("%w: check the latest run or definition before retrying. Reconcile a lost invocation with its original request_id", err)
	case coreHTTPError(422):
		return fmt.Errorf("%w: invalid automation configuration. Preview the definition and check project mappings", err)
	default:
		return err
	}
}
