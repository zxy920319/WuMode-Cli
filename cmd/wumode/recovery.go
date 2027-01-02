package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
)

type recoveryInfo struct {
	Code       string     `json:"code"`
	Operation  string     `json:"operation"`
	Retryable  bool       `json:"retryable"`
	Next       string     `json:"next"`
	RequestID  *uuid.UUID `json:"request_id,omitempty"`
	RetryAfter int        `json:"retry_after_seconds,omitempty"`
}
type quotaDelay int

func (q quotaDelay) Error() string { return coreHTTPError(429).Error() }

func (q quotaDelay) Unwrap() error { return coreHTTPError(429) }

var errConfirmation = errors.New("owner confirmation required")
var errReadback = errors.New("write receipt not verified")
var errReviewExpired = errors.New("review expired; run work again before start")
var errCheckout = errors.New("check the ticket repository and branch")

const checkoutHint = "Use a clean independent worktree for new code. Check only the required branch with git branch --list BRANCH --format='%(worktreepath)'. Preserve local edits."

func inputHint(op string) string {
	switch op {
	case "work", "brief":
		return "Use wumode " + op + " [--project SLUG] NUMBER... or wumode --project UUID " + op + " NUMBER..."
	case "claim", "start":
		return "Use wumode work NUMBER and review the returned start command. It handles claim and readback."
	case "ticket schedule":
		return "Reread work NUMBER on the same route. Only use schedule_if_authorized with planning approval."
	case "ticket edit", "ticket move":
		return "JSON stdin: object_id, row_version, fresh request_id. Move sets parent only. Edit uses top-level fields. For scheduling see work NUMBER."
	}
	return "Check command arguments, required versions and profile."
}

type confirmationRequired struct{ message string }

func (c confirmationRequired) Error() string { return c.message }

func (c confirmationRequired) Unwrap() error { return errConfirmation }

func recoveryFor(op string, err error, write bool) recoveryInfo {
	d := recoveryInfo{Operation: op, Code: "unavailable", Next: "Check configuration and current access."}
	set := func(code, next string) { d.Code = code; d.Next = next }
	var capErr capabilityError
	var quota quotaDelay
	var problem *pack.Problem
	switch {
	case errors.As(err, &problem) && !write:
		set(problem.Code, problem.Action)
		if problem.Code == "invalid_input" {
			d.Next = inputHint(op)
		}
		d.Retryable = problem.Retryable
	case errors.Is(err, errMissingSession):
		set("missing_session", "Use the original session identity and existing project profile.")
	case errors.Is(err, errCredentialInactive):
		set("credential_inactive", "Stop. Check expiration or revocation on this identity.")
	case errors.Is(err, errReviewExpired):
		set("conflict", errReviewExpired.Error())
	case errors.Is(err, errCheckout):
		set("checkout_required", checkoutHint)
	case errors.Is(err, errConfirmation):
		set("confirmation_required", "Review affected ancestors with the owner. Never confirm automatically.")
	case errors.Is(err, errDenied) || errors.Is(err, memoryDenied) || errors.Is(err, coreHTTPError(401)) || errors.Is(err, coreHTTPError(403)):
		set("access_denied", "Stop. Check the original device and grant. Do not switch identities.")
		if op == "memory.preferences" {
			set("preferences_unavailable", "Check personal preference settings and authorization. Keep disabled preferences off.")
		}
	case errors.As(err, &capErr):
		set(string(capErr), "Check the selected target and live capabilities. Do not switch identities.")
		if capErr == "owner_required" {
			d.Next = "Leave this action to the owner in Hub."
		}
	case errors.Is(err, coreHTTPError(409)) || errors.Is(err, memoryChanged):
		set("conflict", "Refresh current versions, ownership and requirements. Reconcile before editing.")
		if op == "ticket schedule" && !write {
			d.Next = inputHint(op)
		}
	case errors.Is(err, coreHTTPError(429)):
		set("rate_limited", "Wait for the provider cooldown before retrying.")
		if errors.As(err, &quota) {
			d.RetryAfter = int(quota)
		}
		d.Retryable = !write
	case errors.Is(err, memoryLag):
		set("index_lag", "Wait for the index and read a fresh snapshot.")
		d.Retryable = !write
	case errors.Is(err, errCoreVersion) || errors.Is(err, coreHTTPError(426)):
		set("unsupported", "Check Hub and client versions.")
	case errors.Is(err, invalid) || errors.Is(err, coreHTTPError(400)) || errors.Is(err, coreHTTPError(422)) || errors.Is(err, memoryInvalid):
		set("invalid_input", inputHint(op))
	case errors.Is(err, coreHTTPError(404)) || errors.Is(err, memoryMissing):
		set("not_found", "Verify the target and current access.")
	case write:
		set("write_unknown", "Read back before retrying. Keep the original session, payload and request_id.")
	case errors.Is(err, errCoreConnection) || errors.Is(err, errOffline) || errors.Is(err, memoryDown) || errors.Is(err, coreHTTPError(503)):
		set("offline", "Check connectivity and service health.")
		d.Retryable = true
	}
	if write && d.Code != "write_unknown" {
		d.Next += " Reconcile with the original session, payload and request_id."
	}
	return d
}

// Existing entry points opt in. Never forward dynamic diagnostics or input.
func withRecovery(args []string, dir, native string, in io.Reader, out io.Writer) error {
	_, rest, err := takeSessionFlag(args)
	a := packArgs(rest)
	if err == nil && len(a) >= 2 && a[0] == "ticket" && dailyOps["ticket "+a[1]] != "" {
		return run(args, dir, native, in, out)
	}
	if err != nil || len(a) == 0 || !slices.Contains([]string{"status", "overview", "next", "brief", "work", "capabilities", "context", "history", "manage", "business", "memory", "claim", "start", "complete", "report", "ack", "resume", "block", "handoff", "retarget"}, a[0]) {
		return fmt.Errorf("usage: --errors json [route] COMMAND")
	}
	op := a[0]
	write := !slices.Contains([]string{"status", "overview", "next", "brief", "work", "capabilities", "context", "history"}, op)
	if op == "memory" && len(a) == 2 && a[1] == "work" && in != nil {
		raw, e := io.ReadAll(io.LimitReader(in, 1<<20+1))
		if e != nil {
			return invalid
		}
		in = bytes.NewReader(raw)
		var q struct{ Action string }
		if json.Unmarshal(raw, &q) == nil && q.Action == "preferences" {
			op = "memory.preferences"
			write = false
		}
	}
	var b bytes.Buffer
	err = run(args, dir, native, in, &b)
	var partial packExit
	if err == nil || (op == "work" || op == "brief") && errors.As(err, &partial) {
		if _, e := b.WriteTo(out); e != nil {
			return e
		}
		return err
	}
	d := recoveryFor(op, err, write)
	if e := json.NewEncoder(out).Encode(d); e != nil {
		return e
	}
	return errors.New(d.Code)
}
