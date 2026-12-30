package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Only expose the capability contract, never a status response or unvalidated
// request data. Discovery is not an execution and does not update the journal.
type capabilityOperation struct {
	Status string `json:"status"`
	Target string `json:"target"`
	Entry  string `json:"entry,omitempty"`
	Reason string `json:"reason,omitempty"`
	Next   string `json:"next,omitempty"`
}
type capabilityCatalog struct {
	Protocol   int                            `json:"protocol_version"`
	Workspace  uuid.UUID                      `json:"workspace_id"`
	Project    uuid.UUID                      `json:"project_id"`
	Actor      uuid.UUID                      `json:"actor_id"`
	Operations map[string]capabilityOperation `json:"operations"`
}

type capabilityResult struct {
	Session uuid.UUID         `json:"session_id"`
	Device  uuid.UUID         `json:"device_id"`
	Context capabilityCatalog `json:"context"`
}

func capabilityFailure(out io.Writer, status string) error {
	next := map[string]string{
		"unauthorized":        "Check owner authorization for this device and project.",
		"credential_inactive": "Check revocation or expiry with the owner. Do not retry under another identity.",
		"target_mismatch":     "Verify the selected project, device and Hub.",
		"unsupported":         "Check the Hub version and capabilities protocol.",
		"offline":             "Check Hub connectivity and retry this read.",
		"unavailable":         "Check Hub service health and retry this read.",
		"unconfigured":        "Check the local device profile and session.",
		"unresolved":          "Use wumode projects --diagnostics or select an explicit device and project.",
		"invalid_response":    "Verify the Hub response and CLI version.",
	}[status]
	if next == "" {
		status, next = "unresolved", "Run wumode projects --diagnostics."
	}
	if err := json.NewEncoder(out).Encode(map[string]string{"status": status, "next": next}); err != nil {
		return err
	}
	return fmt.Errorf("capabilities: %s", status)
}

func capabilityProblem(err error) string {
	if errors.Is(err, coreHTTPError(429)) {
		return "unavailable"
	}
	var problem capabilityError
	if errors.As(err, &problem) {
		return string(problem)
	}
	switch err {
	case errCredentialInactive:
		return "credential_inactive"
	case coreHTTPError(401), coreHTTPError(403), errDenied:
		return "unauthorized"
	case coreHTTPError(404), errAmbiguous, errUnresolved:
		return "target_mismatch"
	case coreHTTPError(400), coreHTTPError(426), errCoreVersion:
		return "unsupported"
	case errCoreConnection, errOffline:
		return "offline"
	case coreHTTPError(429), coreHTTPError(500), coreHTTPError(502), coreHTTPError(503), coreHTTPError(504):
		return "unavailable"
	case invalid:
		return "unconfigured"
	default:
		return "invalid_response"
	}
}

func queryCapabilities(p profile, device uuid.UUID, out io.Writer) error {
	return routeCapabilities(p, projectAccess{Device: device}, out)
}

func routeCapabilities(p profile, route projectAccess, out io.Writer) error {
	// A legacy Hub can reject unknown manage kinds as write operations. Never
	// infer support from project scopes or send that request to an old Hub.
	s, err := p.call("status", remote.Request{})
	if err != nil {
		return capabilityFailure(out, capabilityProblem(err))
	}
	var status struct {
		Workspace uuid.UUID `json:"workspace_id"`
		Project   uuid.UUID `json:"project_id"`
		Version   int       `json:"capabilities_version"`
	}
	if json.Unmarshal(s.Context, &status) != nil {
		return capabilityFailure(out, "invalid_response")
	}
	if status.Project != p.Project || route.Device != uuid.Nil && s.Device != route.Device || route.Workspace != uuid.Nil && status.Workspace != route.Workspace {
		return capabilityFailure(out, "target_mismatch")
	}
	if status.Version != 1 {
		return capabilityFailure(out, "unsupported")
	}
	if status.Workspace == uuid.Nil {
		return capabilityFailure(out, "invalid_response")
	}
	c, err := p.readCatalog(s, status.Workspace)
	if err != nil {
		return capabilityFailure(out, capabilityProblem(err))
	}
	return json.NewEncoder(out).Encode(capabilityResult{Session: s.Session, Device: s.Device, Context: c})
}

type capabilityError string

func (e capabilityError) Error() string { return "capabilities: " + string(e) }

// Use the same identity and protocol validation for explicit reads and pickup.
func (p profile) readCatalog(s remote.Response, workspace uuid.UUID) (capabilityCatalog, error) {
	return validateCatalog(p.call, p.Project, s, workspace)
}

func validateCatalog(call func(string, remote.Request) (remote.Response, error), project uuid.UUID, s remote.Response, workspace uuid.UUID) (capabilityCatalog, error) {
	r, err := call("manage", remote.Request{Kind: "capabilities"})
	if err != nil {
		return capabilityCatalog{}, err
	}
	var c capabilityCatalog
	if json.Unmarshal(r.Context, &c) != nil {
		return capabilityCatalog{}, capabilityError("invalid_response")
	}
	if r.Device != s.Device || r.Session != s.Session || c.Project != project || c.Workspace != workspace {
		return capabilityCatalog{}, capabilityError("target_mismatch")
	}
	if c.Protocol != 1 {
		return capabilityCatalog{}, capabilityError("unsupported")
	}
	if c.Actor == uuid.Nil || len(c.Operations) == 0 {
		return capabilityCatalog{}, capabilityError("invalid_response")
	}
	for name, op := range c.Operations {
		if name == "" || (op.Target != "project" && op.Target != "workspace") {
			return capabilityCatalog{}, capabilityError("invalid_response")
		}
		switch op.Status {
		case "available":
			if op.Entry == "" {
				return capabilityCatalog{}, capabilityError("invalid_response")
			}
		case "conditional", "denied", "owner_required", "unsupported":
			if op.Reason == "" || op.Next == "" {
				return capabilityCatalog{}, capabilityError("invalid_response")
			}
		default:
			return capabilityCatalog{}, capabilityError("invalid_response")
		}
	}
	return c, nil
}

// Resolve without applyCheckout's slug cache writes or projects --access's
// automatic pickup. A failed checkout match must never fall back to a default.
func checkoutCapabilities(dir, native string, out io.Writer) error {
	checkout, err := findCheckout("")
	if errors.Is(err, errNoCheckout) {
		p, err := threadProfile(dir, native)
		if err != nil {
			return capabilityFailure(out, "unconfigured")
		}
		return queryCapabilities(p, uuid.Nil, out)
	}
	if err != nil {
		return capabilityFailure(out, "target_mismatch")
	}
	rows, failures, err := probeSelection(dir, native, uuid.Nil, &checkout)
	if err != nil {
		return capabilityFailure(out, "unconfigured")
	}
	if len(rows) == 0 {
		if len(failures) > 1 {
			return capabilityFailure(out, "unresolved")
		}
		for reason := range failures {
			switch reason {
			case "invalid_profile":
				reason = "unconfigured"
			case "device_mismatch":
				reason = "target_mismatch"
			case "timeout":
				reason = "offline"
			case "probe_failed":
				reason = "invalid_response"
			}
			return capabilityFailure(out, reason)
		}
		return capabilityFailure(out, "unconfigured")
	}
	opts := resolveOptions{ReadOnly: true}
	if e, ok := checkoutExecution(dir, native); ok {
		opts.Pinned = e.Device
	}
	resolved, err := resolveCheckoutFromRows(dir, native, checkout, rows, opts)
	if err != nil {
		if errors.Is(err, errDenied) && len(failures) > 0 {
			return capabilityFailure(out, "unresolved")
		}
		if errors.Is(err, invalid) {
			return capabilityFailure(out, "target_mismatch")
		}
		return capabilityFailure(out, capabilityProblem(err))
	}
	if opts.Pinned != uuid.Nil && resolved.Access.Device != opts.Pinned {
		return capabilityFailure(out, "target_mismatch")
	}
	p, err := profileFor(native, resolved.Access)
	if err != nil {
		return capabilityFailure(out, "target_mismatch")
	}
	return routeCapabilities(p, resolved.Access, out)
}
