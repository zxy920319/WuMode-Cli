package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const initiatePointerLimit = 800
const initiateCharterRef = "reference:witchup-collaboration"

type initiateCandidate struct {
	ProjectID  string `json:"project_id"`
	Origin     string `json:"origin,omitempty"`
	Repository string `json:"repository,omitempty"`
}

type initiateResult struct {
	Status              string              `json:"status"`
	ProjectID           string              `json:"project_id,omitempty"`
	ProjectSlug         string              `json:"project_slug,omitempty"`
	DeviceID            string              `json:"device_id,omitempty"`
	Origin              string              `json:"origin,omitempty"`
	Source              string              `json:"source,omitempty"`
	InstructionRevision string              `json:"instruction_revision,omitempty"`
	CharterRef          string              `json:"charter_ref,omitempty"`
	Next                string              `json:"next"`
	Pointer             string              `json:"pointer"`
	Candidates          []initiateCandidate `json:"candidates,omitempty"`
}

func validateInitiateResult(res initiateResult) error {
	switch res.Status {
	case "ready", "unbound", "ambiguous", "denied", "offline", "no_session":
	default:
		return fmt.Errorf("invalid initiate status: %s", res.Status)
	}
	if n := utf8.RuneCountInString(res.Pointer); n > initiatePointerLimit {
		return fmt.Errorf("initiate pointer exceeds %d Unicode code points (%d)", initiatePointerLimit, n)
	}
	return nil
}

func writeInitiateResult(out io.Writer, res initiateResult) error {
	if err := validateInitiateResult(res); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(res)
}

func classifyNoAccess(failures map[string]int) string {
	hasDenied := failures["revoked_or_invalid"] > 0 || failures["access_denied"] > 0
	hasOffline := failures["timeout"] > 0 || failures["probe_failed"] > 0
	if hasOffline && !hasDenied {
		return "offline"
	}
	return "denied"
}

func buildReadyPointer(res initiateResult) string {
	prefix := "wumode"
	if res.DeviceID != "" {
		prefix += " --device " + res.DeviceID
	}
	if res.ProjectID != "" {
		prefix += " --project " + res.ProjectID
	}
	var b strings.Builder
	fmt.Fprintf(&b, "WuMode ready: project=%s", res.ProjectID)
	if res.ProjectSlug != "" {
		fmt.Fprintf(&b, " (%s)", res.ProjectSlug)
	}
	fmt.Fprintf(&b, ", source=%s", res.Source)
	if res.InstructionRevision != "" {
		fmt.Fprintf(&b, ", instructions=%s", res.InstructionRevision)
	}
	fmt.Fprintf(&b, ". Before project work, read overview/published instructions via `%s overview` and charter `%s` via memory status+charter if needed.", prefix, initiateCharterRef)
	return b.String()
}

func collectCandidates(dir, native string, rows []projectAccess) []initiateCandidate {
	seen := map[uuid.UUID]bool{}
	out := make([]initiateCandidate, 0, len(rows))
	for _, row := range rows {
		if seen[row.Project] {
			continue
		}
		seen[row.Project] = true
		cand := initiateCandidate{
			ProjectID: row.Project.String(),
			Origin:    row.Origin,
		}
		if p, _, err := profileFor(dir, native, row); err == nil {
			if name, ovErr := overviewRepository(p); ovErr == nil && name != "" {
				cand.Repository = name
			}
		}
		out = append(out, cand)
	}
	return out
}

// initiateCommand performs a strictly read-only session startup check.
// It never writes project.yaml, project-map.json, or any Hub/ticket state.
func initiateCommand(dir, native, cwd string, explicitDevice, explicitProject uuid.UUID, out io.Writer) error {
	if native == "" {
		return writeInitiateResult(out, initiateResult{
			Status:  "no_session",
			Next:    "set --session, WUMODE_SESSION_ID, WITCHUP_SESSION_ID, CODEX_THREAD_ID, or ANTIGRAVITY_CONVERSATION_ID and rerun wumode initiate",
			Pointer: "WuMode no_session: no supported session identity was found. Do not generate a random session id; set a stable session variable and rerun `wumode initiate`.",
		})
	}
	if dir == "" {
		return writeInitiateResult(out, initiateResult{
			Status:  "denied",
			Next:    "configure an authorized WuMode device before starting project work",
			Pointer: "WuMode denied: no device configuration directory is available. Stop without switching identity.",
		})
	}

	// Explicit --project (with optional --device) bypasses checkout discovery.
	if explicitProject != uuid.Nil {
		rows, failures, err := probeAccess(dir, native, explicitDevice)
		if err != nil {
			return writeInitiateResult(out, initiateResult{
				Status:  "denied",
				Next:    "check local device configuration and rerun wumode initiate",
				Pointer: "WuMode denied: unable to verify authorized device access. Stop without switching identity.",
			})
		}
		if len(rows) == 0 {
			status := classifyNoAccess(failures)
			if status == "offline" {
				return writeInitiateResult(out, initiateResult{
					Status:  "offline",
					Next:    "check Hub connectivity and rerun wumode initiate",
					Pointer: "WuMode offline: Hub is unreachable; project rules could not be verified. Do not assume instructions are loaded.",
				})
			}
			return writeInitiateResult(out, initiateResult{
				Status:  "denied",
				Next:    "verify owner authorization for this device and project; do not switch identity",
				Pointer: "WuMode denied: this device is not authorized for the requested project (or access expired/was revoked). Stop without switching identity.",
			})
		}
		route, err := pickRoute(rows, explicitProject, explicitDevice)
		if err != nil {
			return writeInitiateResult(out, initiateResult{
				Status:  "denied",
				Next:    "verify owner authorization for this device and project; do not switch identity",
				Pointer: "WuMode denied: requested project is not authorized on this device. Stop without switching identity.",
			})
		}
		rev := ""
		if p, _, err := profileFor(dir, native, route); err == nil {
			if _, r, ovErr := overviewInfo(p); ovErr == nil {
				rev = r
			}
		}
		res := initiateResult{
			Status:              "ready",
			ProjectID:           route.Project.String(),
			DeviceID:            route.Device.String(),
			Origin:              route.Origin,
			Source:              "explicit",
			InstructionRevision: rev,
			CharterRef:          initiateCharterRef,
			Next:                "read overview and published instructions before project work",
		}
		res.Pointer = buildReadyPointer(res)
		return writeInitiateResult(out, res)
	}

	// Automatic checkout discovery: YAML first, then Git origin remote matching.
	rows, failures, err := probeAccess(dir, native, explicitDevice)
	if err != nil {
		return writeInitiateResult(out, initiateResult{
			Status:  "denied",
			Next:    "check local device configuration and rerun wumode initiate",
			Pointer: "WuMode denied: unable to inspect authorized projects. Stop without switching identity.",
		})
	}
	if len(rows) == 0 {
		status := classifyNoAccess(failures)
		if status == "offline" {
			return writeInitiateResult(out, initiateResult{
				Status:  "offline",
				Next:    "check Hub connectivity and rerun wumode initiate",
				Pointer: "WuMode offline: Hub is unreachable; project rules could not be verified. Do not assume instructions are loaded.",
			})
		}
		return writeInitiateResult(out, initiateResult{
			Status:  "denied",
			Next:    "authorize this device in Hub or verify grant expiry/revocation; do not switch identity",
			Pointer: "WuMode denied: no authorized device/project grant is active. Stop without switching identity.",
		})
	}

	checkout, findErr := findCheckout(cwd)
	if errors.Is(findErr, errNoCheckout) {
		return writeInitiateResult(out, initiateResult{
			Status:     "unbound",
			Next:       "pass --project <uuid> or work inside a recognized project checkout",
			Pointer:    "WuMode unbound: current directory is not a recognized project checkout (no YAML binding or Git origin). Do not assume project rules are loaded.",
			Candidates: collectCandidates(dir, native, rows),
		})
	}
	if findErr != nil {
		return writeInitiateResult(out, initiateResult{
			Status:     "unbound",
			Next:       "fix the project binding file or pass --project <uuid>",
			Pointer:    "WuMode unbound: checkout binding could not be read cleanly. Do not assume project rules are loaded.",
			Candidates: collectCandidates(dir, native, rows),
		})
	}

	resolved, err := resolveCheckoutFromRows(dir, native, checkout, rows, resolveOptions{
		Pinned:   explicitDevice,
		ReadOnly: true,
	})
	if err != nil {
		switch {
		case errors.Is(err, errDenied):
			return writeInitiateResult(out, initiateResult{
				Status:  "denied",
				Next:    "verify owner authorization for this device and project; do not switch identity",
				Pointer: "WuMode denied: access to the matched project was denied, expired, or revoked. Stop without switching identity.",
			})
		case errors.Is(err, errOffline):
			return writeInitiateResult(out, initiateResult{
				Status:  "offline",
				Next:    "check Hub connectivity and rerun wumode initiate",
				Pointer: "WuMode offline: Hub is unreachable while matching this repository. Do not assume project rules are loaded.",
			})
		case errors.Is(err, errAmbiguous):
			return writeInitiateResult(out, initiateResult{
				Status:     "ambiguous",
				Next:       "choose the intended project explicitly with --project <uuid>",
				Pointer:    "WuMode ambiguous: current directory matched multiple authorized projects. Ask the user or pass --project <uuid>; do not guess.",
				Candidates: collectCandidates(dir, native, rows),
			})
		default:
			return writeInitiateResult(out, initiateResult{
				Status:     "unbound",
				Next:       "pass --project <uuid> or ask the user which authorized project applies",
				Pointer:    "WuMode unbound: current checkout did not match any authorized Hub project. Do not assume project rules are loaded.",
				Candidates: collectCandidates(dir, native, rows),
			})
		}
	}

	rev := ""
	if p, _, err := profileFor(dir, native, resolved.Access); err == nil {
		if _, r, ovErr := overviewInfo(p); ovErr == nil {
			rev = r
		}
	}
	res := initiateResult{
		Status:              "ready",
		ProjectID:           resolved.Access.Project.String(),
		ProjectSlug:         resolved.Checkout.Slug,
		DeviceID:            resolved.Access.Device.String(),
		Origin:              resolved.Access.Origin,
		Source:              resolved.Source,
		InstructionRevision: rev,
		CharterRef:          initiateCharterRef,
		Next:                "read overview and published instructions before project work",
	}
	res.Pointer = buildReadyPointer(res)
	return writeInitiateResult(out, res)
}
