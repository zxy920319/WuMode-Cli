package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestRememberAndReadExecution(t *testing.T) {
	dir := t.TempDir()
	execution, ticket, project, device := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	snapshot := uuid.New()
	rememberExecution(dir, "native-1", profile{Project: project}, remote.Response{
		Execution: &execution,
		Ticket:    &ticket,
		TicketKey: "WI-1",
		Device:    device,
		Snapshot:  &snapshot,
		Version:   3,
		Context:   json.RawMessage(`{"ticket":"WI-1"}`),
	})
	raw, err := os.ReadFile(filepath.Join(dir, "WuMode", "executions", execution.String()+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var state executionState
	if json.Unmarshal(raw, &state) != nil || state.Execution != execution || state.TicketKey != "WI-1" || state.Native != "native-1" || state.Version != 3 {
		t.Fatalf("%s", raw)
	}
}
