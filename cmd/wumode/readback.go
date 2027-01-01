package main

import (
	"fmt"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func sameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Write receipts do not assert caller ownership. Only context can do that.
func verifyReadback(action string, before, receipt, after remote.Response) error {
	fail := fmt.Errorf("%s %s: receipt and current execution do not agree; reconcile before continuing", action, before.TicketKey)
	if before.Session == uuid.Nil || before.Device == uuid.Nil || before.Ticket == nil || before.Snapshot == nil || before.TicketKey == "" || after.ContextChanged {
		return fail
	}
	for _, r := range []remote.Response{receipt, after} {
		if r.Session != before.Session || r.Device != before.Device || !sameID(before.Ticket, r.Ticket) || r.TicketKey != before.TicketKey || !sameID(before.Snapshot, r.Snapshot) || r.Version < before.Version {
			return fail
		}
	}
	if after.Version != receipt.Version || after.State != receipt.State {
		return fail
	}
	active := after.Assigned && after.Execution != nil && *after.Execution != uuid.Nil && sameID(after.Execution, receipt.Execution)
	switch action {
	case "claim":
		if after.State == "todo" && after.Assigned && after.Execution == nil {
			return nil
		}
	case "start":
		if active && after.State == "in_progress" {
			return nil
		}
	case "report":
		if active && sameID(before.Execution, after.Execution) && after.State == before.State {
			return nil
		}
	case "complete":
		if after.State == "done" && before.Execution != nil && sameID(before.Execution, receipt.Execution) && (after.Execution == nil || sameID(before.Execution, after.Execution)) {
			return nil
		}
	}
	return fail
}

func resumeChecked(dir, native string, p profile, view ticketView) error {
	if view.State != "in_progress" || view.ContextChanged || !view.Assigned || view.Execution == nil || *view.Execution == uuid.Nil || view.Snapshot == nil {
		return fmt.Errorf("%s: check state, assignment and changed requirements before resuming", view.TicketKey)
	}
	if view.Requirements.Ticket.Type == "code" {
		if _, err := checkedWorkspace(p, view, true); err != nil {
			return err
		}
	}
	rememberExecution(dir, native, p, view.Response)
	return nil
}
