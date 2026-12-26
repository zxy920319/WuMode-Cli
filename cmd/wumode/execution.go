package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type executionState struct {
	Execution uuid.UUID       `json:"execution_id"`
	Ticket    uuid.UUID       `json:"ticket_id,omitempty"`
	TicketKey string          `json:"ticket_key,omitempty"`
	Project   uuid.UUID       `json:"project_id"`
	Device    uuid.UUID       `json:"device_id"`
	Native    string          `json:"native_id"`
	Snapshot  uuid.UUID       `json:"snapshot_id,omitempty"`
	Version   int64           `json:"row_version,omitempty"`
	Checkout  string          `json:"checkout,omitempty"`
	Workspace string          `json:"workspace,omitempty"`
	Context   json.RawMessage `json:"context,omitempty"`
	UpdatedAt string          `json:"updated_at"`
}

func loadExecutions(dir string) []executionState {
	out, _ := readExecutions(dir)
	return out
}

func readExecutions(dir string) ([]executionState, error) {
	var out []executionState
	var failure error
	for _, root := range productRoots(dir) {
		entries, err := os.ReadDir(filepath.Join(root, "executions"))
		if err != nil {
			if !os.IsNotExist(err) {
				failure = err
			}
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(root, "executions", entry.Name()))
			if err != nil {
				failure = err
				continue
			}
			var state executionState
			if json.Unmarshal(raw, &state) == nil && state.Execution != uuid.Nil {
				out = append(out, state)
			} else {
				failure = invalid
			}
		}
	}
	return out, failure
}

func saveExecution(dir string, state executionState) error {
	if state.Execution == uuid.Nil {
		return invalid
	}
	state.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := os.MkdirAll(productJoin(dir, "executions"), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(executionPath(dir, state.Execution), append(raw, '\n'), 0600)
}

func rememberExecution(dir, native string, p profile, out remote.Response) {
	if out.Execution == nil || *out.Execution == uuid.Nil {
		return
	}
	state := executionState{
		Execution: *out.Execution,
		Project:   p.Project,
		Device:    out.Device,
		Native:    native,
		Version:   out.Version,
		Context:   out.Context,
		TicketKey: out.TicketKey,
	}
	if out.Ticket != nil {
		state.Ticket = *out.Ticket
	}
	if out.Snapshot != nil {
		state.Snapshot = *out.Snapshot
	}
	if checkout, err := findCheckout(""); err == nil {
		state.Checkout = checkout.Root
		state.Workspace = checkout.WorkDir
	}
	_ = saveExecution(dir, state)
}

func executionCommand(dir string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return json.NewEncoder(out).Encode(loadExecutions(dir))
	}
	if len(args) != 1 {
		return invalid
	}
	id, err := uuid.Parse(args[0])
	if err != nil || id == uuid.Nil || id.String() != args[0] {
		return invalid
	}
	for _, state := range loadExecutions(dir) {
		if state.Execution == id {
			return json.NewEncoder(out).Encode(state)
		}
	}
	return invalid
}
