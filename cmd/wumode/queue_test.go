package main

import (
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestQueueRoundTripKeepsOriginalRequest(t *testing.T) {
	dir := t.TempDir()
	id, key, ticket, snap, exec := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	item := queueItem{
		ID: id, Action: "report", Status: queuePending, RequestID: key,
		Payload: remote.Request{Key: key, Ticket: ticket, Snapshot: snap, Execution: exec, Version: 3, Summary: "offline note"},
		Native:  "native-1", Project: uuid.New(), Ticket: ticket, TicketKey: "WI-4",
		Execution: exec, Snapshot: snap, Version: 3,
	}
	if err := saveQueueItem(dir, item); err != nil {
		t.Fatal(err)
	}
	got := loadQueue(dir)
	if len(got) != 1 || got[0].RequestID != key || got[0].Payload.Summary != "offline note" || got[0].Status != queuePending {
		t.Fatalf("%+v", got)
	}
}

func TestConnectionFailedDetectsHTTPSError(t *testing.T) {
	if !connectionFailed(errString("HTTPS connection failed; retry writes with the original request_id")) {
		t.Fatal("missed connection error")
	}
	if connectionFailed(errString("Core returned HTTP 409")) {
		t.Fatal("treated conflict as offline")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
