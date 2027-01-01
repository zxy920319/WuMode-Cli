package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

const (
	queuePending  = "pending"
	queueUnknown  = "unknown"
	queueConflict = "conflict"
	queueSynced   = "synced"
)

type queueItem struct {
	ID        uuid.UUID       `json:"id"`
	Action    string          `json:"action"`
	Status    string          `json:"status"`
	RequestID uuid.UUID       `json:"request_id"`
	Payload   remote.Request  `json:"payload"`
	CreatedAt string          `json:"created_at"`
	Native    string          `json:"native_id"`
	Project   uuid.UUID       `json:"project_id"`
	Device    uuid.UUID       `json:"device_id,omitempty"`
	Ticket    uuid.UUID       `json:"ticket_id"`
	TicketKey string          `json:"ticket_key"`
	Execution uuid.UUID       `json:"execution_id"`
	Snapshot  uuid.UUID       `json:"snapshot_id"`
	Version   int64           `json:"row_version"`
	Stamp     string          `json:"requirements,omitempty"`
	Detail    string          `json:"detail,omitempty"`
	Raw       json.RawMessage `json:"-"`
}

func queueDir(dir string) string {
	return productJoin(dir, "outbox")
}

func queuePath(dir string, id uuid.UUID) string {
	return filepath.Join(queueDir(dir), id.String()+".json")
}

func loadQueue(dir string) []queueItem {
	var out []queueItem
	root := queueDir(dir)
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			continue
		}
		var item queueItem
		if json.Unmarshal(raw, &item) == nil && item.ID != uuid.Nil && item.RequestID != uuid.Nil {
			out = append(out, item)
		}
	}
	return out
}

func saveQueueItem(dir string, item queueItem) error {
	if item.ID == uuid.Nil || item.RequestID == uuid.Nil {
		return invalid
	}
	if err := os.MkdirAll(queueDir(dir), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(queuePath(dir, item.ID), append(raw, '\n'), 0600)
}

func connectionFailed(err error) bool {
	return err != nil && strings.Contains(err.Error(), "HTTPS connection failed")
}

func localTicket(dir, native, key string, project uuid.UUID) (executionState, bool) {
	var found executionState
	count := 0
	for _, state := range loadExecutions(dir) {
		if state.Project == project && state.Native == native && strings.EqualFold(state.TicketKey, key) && state.Execution != uuid.Nil {
			found = state
			count++
		}
	}
	return found, count == 1
}

func enqueueWrite(dir, native string, p profile, action string, view ticketView, in remote.Request) (queueItem, error) {
	if action != "report" && action != "complete" {
		return queueItem{}, fmt.Errorf("%s must be online", action)
	}
	if view.Ticket == nil || view.Snapshot == nil || view.Execution == nil {
		return queueItem{}, fmt.Errorf("%s has no local execution to continue offline", view.TicketKey)
	}
	status := queueUnknown
	if in.Key == uuid.Nil {
		status = queuePending
		in.Key = uuid.New()
	}
	in.Ticket = *view.Ticket
	in.Snapshot = *view.Snapshot
	in.Execution = *view.Execution
	in.Version = view.Version
	item := queueItem{
		ID: uuid.New(), Action: action, Status: status, RequestID: in.Key, Payload: in,
		CreatedAt: time.Now().UTC().Format(time.RFC3339), Native: native, Project: p.Project,
		Device: view.Device, Ticket: *view.Ticket, TicketKey: view.TicketKey,
		Execution: *view.Execution, Snapshot: *view.Snapshot, Version: view.Version,
		Stamp: requirementStamp(view),
	}
	return item, saveQueueItem(dir, item)
}

func offlineView(state executionState) ticketView {
	ticket, snap, exec := state.Ticket, state.Snapshot, state.Execution
	view := ticketView{Response: remote.Response{
		Ticket: &ticket, TicketKey: state.TicketKey, Snapshot: &snap, Execution: &exec,
		Version: state.Version, Assigned: true, Device: state.Device, State: "in_progress",
		Context: state.Context,
	}}
	_ = json.Unmarshal(state.Context, &view.Requirements)
	return view
}

func syncCommand(p profile, dir, native string, args []string, stdout io.Writer) error {
	confirm := false
	for _, arg := range args {
		if arg == "--confirm" {
			confirm = true
			continue
		}
		return invalid
	}
	items := loadQueue(dir)
	results := []map[string]any{}
	var firstErr error
	for _, item := range items {
		if item.Status == queueSynced || item.Native != native || item.Project != p.Project {
			continue
		}
		result := map[string]any{"id": item.ID, "action": item.Action, "ticket_key": item.TicketKey, "request_id": item.RequestID, "status": item.Status}
		if item.Action == "complete" && !confirm {
			result["status"] = item.Status
			result["detail"] = "complete requires sync --confirm"
			results = append(results, result)
			if firstErr == nil {
				firstErr = fmt.Errorf("complete requires sync --confirm")
			}
			continue
		}
		next, err := syncItem(p, dir, native, item)
		result["status"] = next.Status
		if next.Detail != "" {
			result["detail"] = next.Detail
		}
		results = append(results, result)
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if err := json.NewEncoder(stdout).Encode(map[string]any{"synced": results}); err != nil {
		return err
	}
	return firstErr
}

func syncItem(p profile, dir, native string, item queueItem) (queueItem, error) {
	fresh, err := readTicket(p, item.TicketKey)
	if err != nil {
		if connectionFailed(err) {
			item.Status = queueUnknown
			item.Detail = "hub unreachable; original request kept"
			_ = saveQueueItem(dir, item)
			return item, err
		}
		item.Status = queueConflict
		item.Detail = err.Error()
		_ = saveQueueItem(dir, item)
		return item, err
	}
	if item.Project != p.Project || item.Native != native || (item.Device != uuid.Nil && fresh.Device != item.Device) || fresh.Ticket == nil || *fresh.Ticket != item.Ticket || !fresh.Assigned || fresh.Execution == nil || *fresh.Execution != item.Execution {
		item.Status = queueConflict
		item.Detail = "execution ownership changed; local record kept"
		_ = saveQueueItem(dir, item)
		return item, fmt.Errorf("%s", item.Detail)
	}
	if fresh.Snapshot == nil || *fresh.Snapshot != item.Snapshot || requirementStamp(fresh) != item.Stamp {
		item.Status = queueConflict
		item.Detail = "requirements or snapshot changed; local record kept"
		_ = saveQueueItem(dir, item)
		return item, fmt.Errorf("%s", item.Detail)
	}
	item.Status = queueUnknown
	item.Detail = "sent; result unknown until Hub replies"
	if err := saveQueueItem(dir, item); err != nil {
		return item, err
	}
	payload := item.Payload
	payload.Key = item.RequestID
	out, err := p.call(item.Action, payload)
	if err != nil {
		if connectionFailed(err) {
			item.Status = queueUnknown
			item.Detail = "sent; result unknown"
			_ = saveQueueItem(dir, item)
			return item, err
		}
		item.Status = queueConflict
		item.Detail = err.Error()
		_ = saveQueueItem(dir, item)
		return item, err
	}
	if out.TicketKey == "" {
		out.TicketKey = fresh.TicketKey
	}
	if out.Ticket == nil {
		out.Ticket = fresh.Ticket
	}
	next, err := readTicket(p, item.TicketKey)
	if err == nil {
		err = verifyReadback(item.Action, fresh.Response, out, next.Response)
	}
	if err != nil {
		item.Status = queueUnknown
		item.Detail = "acknowledged, readback unverified; original request kept"
		_ = saveQueueItem(dir, item)
		return item, err
	}
	if item.Action == "report" {
		rememberExecution(dir, native, p, next.Response)
	}
	item.Status = queueSynced
	item.Detail = ""
	_ = saveQueueItem(dir, item)
	return item, nil
}
