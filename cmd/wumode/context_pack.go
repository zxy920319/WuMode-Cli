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
	Key      string   `json:"ticket_key"`
	ID       string   `json:"ticket_id"`
	Mode     string   `json:"mode"`
	Purpose  string   `json:"purpose"`
	Audience string   `json:"audience"`
	Format   string   `json:"format"`
	Budget   int      `json:"budget_units"`
	Memory   string   `json:"memory"`
	Shared   bool     `json:"include_shared"`
	Topics   []string `json:"topics"`
	Baseline string   `json:"baseline_id"`
}

func parsePackRequest(src io.Reader) (packRequest, error) {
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
		case "ticket_key", "ticket_id", "mode", "purpose", "audience", "format", "budget_units", "memory", "include_shared", "topics", "baseline_id":
			if v == nil {
				return req, invalid
			}
		default:
			return req, invalid
		}
	}
	req = packRequest{Mode: "preview", Purpose: "handoff", Audience: "self", Format: "markdown", Budget: 32000, Memory: "optional"}
	if json.Unmarshal(data, &req) != nil || (fields["ticket_key"] == nil) == (fields["ticket_id"] == nil) {
		return req, invalid
	}
	if fields["ticket_key"] != nil {
		if !ticketKeyPattern.MatchString(req.Key) {
			return req, invalid
		}
		req.Key = strings.ToUpper(req.Key)
	} else if id, err := uuid.Parse(req.ID); err != nil || id == uuid.Nil || id.String() != req.ID {
		return req, invalid
	}
	if req.Baseline != "" && !packLabel.MatchString(req.Baseline) {
		return req, invalid
	}
	if req.Audience != "self" || req.Budget < 512 || req.Budget > 128000 || len(req.Topics) > 4 ||
		!slices.Contains([]string{"handoff", "review", "resume", "recovery"}, req.Purpose) ||
		!slices.Contains([]string{"markdown", "json"}, req.Format) ||
		!slices.Contains([]string{"off", "optional", "required"}, req.Memory) ||
		!slices.Contains([]string{"pointer", "preview", "full", "delta"}, req.Mode) ||
		(fields["baseline_id"] != nil && req.Mode != "delta") {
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
	if err := json.NewEncoder(out).Encode(body); err != nil {
		return err
	}
	if code != 0 {
		return packExit(code)
	}
	return nil
}

func isPackCommand(args []string) bool {
	if len(args) >= 2 && args[0] == "--device" {
		args = args[2:]
	}
	if len(args) >= 2 && args[0] == "--project" {
		args = args[2:]
	}
	return len(args) > 0 && args[0] == "compile-context"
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
		slot := existingJoin(dir, "projects", id.String())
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
	req, err := parsePackRequest(src)
	if err != nil || args[len(args)-1] != "compile-context" || slices.Index(args, "compile-context") != len(args)-1 {
		return fail(pack.Fail("invalid_input"))
	}
	if req.Mode == "delta" {
		if req.Baseline == "" {
			return fail(pack.Fail("baseline_required"))
		}
		return fail(pack.Fail("unsupported_mode"))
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
	r, err := readPack(req, p.Project, route, call, p.openPackMemory(dir, route, deadline))
	return writePack(out, r, err)
}
