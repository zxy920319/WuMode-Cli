package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/core/canonical"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type packRequest struct {
	reviewCharter bool // internal read-only work path, never accepted from JSON

	Keys        []string `json:"ticket_keys"`
	Key         string   `json:"ticket_key"`
	ID          string   `json:"ticket_id"`
	Mode        string   `json:"mode"`
	Purpose     string   `json:"purpose"`
	Audience    string   `json:"audience"`
	Format      string   `json:"format"`
	Budget      int      `json:"budget_units"`
	Memory      string   `json:"memory"`
	Shared      bool     `json:"include_shared"`
	AutoCharter bool     `json:"-"`
	Topics      []string `json:"topics"`
	Baseline    string   `json:"baseline_id"`
	Present     bool     `json:"context_present"`
	Viewed      string   `json:"viewed_content_id"`
}

func parsePackRequest(src io.Reader) (packRequest, error) {
	return parseContextOperation(src, "compile-context")
}

func parseContextOperation(src io.Reader, op string) (packRequest, error) {
	const limit = 16 << 10
	var req packRequest
	data, err := io.ReadAll(io.LimitReader(src, limit+1))
	if err != nil || len(data) > limit {
		return req, invalid
	}
	parsed, err := canonical.Parse(data)
	fields, ok := parsed.(map[string]any)
	if err != nil || !ok {
		return req, invalid
	}
	for k, v := range fields {
		switch k {
		case "ticket_keys", "ticket_key", "ticket_id", "mode", "purpose", "audience", "format", "budget_units", "memory", "include_shared", "topics", "baseline_id", "context_present", "viewed_content_id":
			if v == nil {
				return req, invalid
			}
		default:
			return req, invalid
		}
	}
	req = packRequest{Mode: "preview", Purpose: "handoff", Audience: "self", Format: "markdown", Budget: 32000, Memory: "optional"}
	if json.Unmarshal(data, &req) != nil {
		return req, invalid
	}
	// Omission permits only the published project charter, never a
	// shared search. Explicit false and memory=off remain hard limits.
	req.AutoCharter = fields["include_shared"] == nil && req.Memory != "off"
	if req.Purpose == "work" && fields["mode"] == nil {
		req.Mode = "full"
	}
	if req.Mode == "full" && fields["budget_units"] == nil {
		req.Budget = 64000
	}
	if op == "forget" {
		if len(fields) != 1 || !validBaselineID(req.Baseline) {
			return req, invalid
		}
		return req, nil
	}
	if op == "save" {
		if req.Mode != "full" || !validChunk.MatchString(req.Viewed) {
			return req, invalid
		}
	} else if fields["viewed_content_id"] != nil {
		return req, invalid
	}
	if fields["ticket_keys"] != nil {
		if req.Purpose != "work" || op != "compile-context" || req.Mode != "full" || fields["ticket_id"] != nil || fields["ticket_key"] != nil || len(req.Keys) < 1 || len(req.Keys) > 16 || fields["format"] != nil {
			return req, invalid
		}
		seen := map[string]bool{}
		for i, key := range req.Keys {
			key = strings.ToUpper(key)
			if !ticketKeyPattern.MatchString(key) || seen[key] {
				return req, invalid
			}
			req.Keys[i], seen[key] = key, true
		}
	} else if (fields["ticket_key"] == nil) == (fields["ticket_id"] == nil) {
		return req, invalid
	} else if fields["ticket_key"] != nil {
		if !ticketKeyPattern.MatchString(req.Key) {
			return req, invalid
		}
		req.Key = strings.ToUpper(req.Key)
	} else if id, err := uuid.Parse(req.ID); err != nil || id == uuid.Nil || id.String() != req.ID {
		return req, invalid
	}
	if req.Baseline != "" && !validBaselineID(req.Baseline) {
		return req, invalid
	}
	if req.Audience != "self" || req.Budget < 512 || req.Budget > 128000 || len(req.Topics) > 4 ||
		!slices.Contains([]string{"handoff", "review", "resume", "recovery", "work"}, req.Purpose) ||
		!slices.Contains([]string{"markdown", "json"}, req.Format) ||
		!slices.Contains([]string{"off", "optional", "required"}, req.Memory) ||
		!slices.Contains([]string{"pointer", "preview", "full", "delta"}, req.Mode) ||
		((fields["baseline_id"] != nil || fields["context_present"] != nil) && req.Mode != "delta") {
		return req, invalid
	}
	for _, topic := range req.Topics {
		if strings.TrimSpace(topic) == "" || utf8.RuneCountInString(topic) > 64 ||
			strings.IndexFunc(topic, func(r rune) bool {
				return !(unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || strings.ContainsRune(" -_+#", r))
			}) >= 0 {
			return req, invalid
		}
	}
	return req, nil
}

type packExit int

func (e packExit) Error() string { return "compile-context did not return a complete package" }

func packFailure(err error) *pack.Problem {
	var problem *pack.Problem
	if errors.As(err, &problem) {
		return problem
	}
	switch {
	case errors.Is(err, capabilityError("target_mismatch")), errors.Is(err, coreHTTPError(401)), errors.Is(err, coreHTTPError(403)), errors.Is(err, errCredentialInactive), errors.Is(err, errDenied), errors.Is(err, invalid):
		return pack.Fail("access_denied")
	case errors.Is(err, coreHTTPError(409)):
		return pack.Fail("source_changed")
	case errors.Is(err, errCoreVersion), errors.Is(err, coreHTTPError(426)):
		return pack.Fail("unsupported_version")
	case errors.Is(err, coreHTTPError(404)):
		return pack.Fail("required_unavailable")
	default:
		return pack.Fail("source_unavailable")
	}
}

type compactPackWriter struct{ io.Writer }

func writePack(out io.Writer, r pack.Result, err error) error {
	code := 0
	var body any = r
	if err != nil {
		p := packFailure(err)
		body = p
		switch p.Code {
		case "invalid_input":
			code = 2
		case "access_denied":
			code = 3
		case "source_changed":
			code = 4
		case "budget_required":
			code = 5
		case "source_unavailable", "required_unavailable":
			code = 6
		default:
			code = 8
		}
	} else if r.Status == "partial" {
		code = 7
	}
	if _, ok := out.(compactPackWriter); ok && err == nil {
		body = r.Compact()
	}
	if err := json.NewEncoder(out).Encode(body); err != nil {
		return err
	}
	if code != 0 {
		return packExit(code)
	}
	return nil
}

func isPackCommand(args []string) bool {
	args = packArgs(args)
	return len(args) > 0 && (args[0] == "compile-context" || args[0] == "context-baseline")
}

func packArgs(args []string) []string {
	if len(args) >= 2 && args[0] == "--device" {
		args = args[2:]
	}
	if len(args) >= 2 && args[0] == "--project" {
		args = args[2:]
	}
	return args
}

// Resolve only the requested registration. Do not call init, persist a
// checkout mapping, pick up a grant, or write the execution journal.
func packProfile(args []string, dir, native string) (profile, projectAccess, error) {
	var route projectAccess
	if dir == "" || native == "" {
		return profile{}, route, errDenied
	}
	if args[0] == "--device" {
		id, err := uuid.Parse(args[1])
		if err != nil || id == uuid.Nil || id.String() != args[1] {
			return profile{}, route, pack.Fail("invalid_input")
		}
		route.Device = id
		route.Explicit = true
		dir = deviceDir(dir, id)
		args = args[2:]
	}
	if args[0] == "--project" {
		id, err := uuid.Parse(args[1])
		if err != nil || id == uuid.Nil || id.String() != args[1] {
			return profile{}, route, pack.Fail("invalid_input")
		}
		route.Project = id
		slot := productJoin(dir, "projects", id.String())
		if _, err := os.Stat(slot); !os.IsNotExist(err) {
			dir = slot
		}
	} else if route.Device == uuid.Nil {
		opts := resolveOptions{ReadOnly: true}
		if e, ok := checkoutExecution(dir, native); ok {
			opts.Pinned = e.Device
		}
		resolved, err := resolveCheckoutWithOptions(dir, native, "", opts)
		if err == nil {
			p, e := profileFor(native, resolved.Access)
			return p, resolved.Access, e
		}
		if !errors.Is(err, errNoCheckout) {
			return profile{}, route, err
		}
	} else {
		return profile{}, route, pack.Fail("invalid_input")
	}
	p, err := threadProfile(dir, native)
	if err != nil || route.Project != uuid.Nil && p.Project != route.Project {
		return profile{}, route, errDenied
	}
	return p, route, nil
}

func contextPackCommand(args []string, dir, native string, src io.Reader, out io.Writer) error {
	fail := func(err error) error { return writePack(out, pack.Result{}, err) }
	cmd := packArgs(args)
	op := "compile-context"
	if len(cmd) == 2 && cmd[0] == "context-baseline" && (cmd[1] == "save" || cmd[1] == "forget") {
		op = cmd[1]
	} else if len(cmd) != 1 || cmd[0] != op {
		return fail(pack.Fail("invalid_input"))
	}
	req, err := parseContextOperation(src, op)
	if err != nil {
		return fail(pack.Fail("invalid_input"))
	}
	if op == "forget" {
		if dir == "" || ForgetManifest(dir, req.Baseline) != nil {
			return fail(pack.Fail("baseline_required"))
		}
		return json.NewEncoder(out).Encode(map[string]bool{"forgotten": true})
	}
	if req.Mode == "delta" && (!req.Present || req.Baseline == "") {
		return fail(pack.Fail("baseline_required"))
	}
	p, route, err := packProfile(args, dir, native)
	if err != nil {
		return fail(err)
	}
	if !validOrigin(p.Origin) || p.Token == "" || p.Project == uuid.Nil || p.Native != native {
		return fail(errDenied)
	}
	client, err := p.httpsClient()
	if err != nil {
		return fail(err)
	}
	defer client.CloseIdleConnections()
	deadline := time.Now().Add(15 * time.Second)
	call := func(action string, in remote.Request) (remote.Response, error) {
		client.Timeout = time.Until(deadline)
		if client.Timeout <= 0 {
			return remote.Response{}, errOffline
		}
		return p.callWithClient(client, action, in)
	}
	mem := p.openPackMemory(dir, route, deadline)
	if req.Mode == "delta" || op == "save" {
		return baselineOperation(dir, native, p, route, req, call, mem, out)
	}
	if len(req.Keys) > 0 {
		view, err := readWork(req, p.Project, route, call, mem)
		if err != nil {
			return fail(err)
		}
		return json.NewEncoder(out).Encode(view)
	}
	r, err := readPack(req, p.Project, route, call, mem)
	return writePack(out, r, err)
}
