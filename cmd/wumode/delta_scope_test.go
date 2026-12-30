package main

import (
	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"testing"
)

func TestDeltaScope(t *testing.T) {
	who := readerIdentity{Grant: uuid.New()}
	req := packRequest{Topics: []string{"review"}}
	b := pack.Basis{CompilerVersion: "1", PolicyVersion: "1"}
	id := uuid.New()
	s := scopeOf(remote.Response{Assigned: true, Execution: &id})
	digest := func() string { return req.baselineBinding("ticket", "session", who, s, b) }
	old := digest()
	b.RowVersion++
	if digest() != old {
		t.Fatal("normal edits must remain comparable")
	}
	for _, change := range []func(){func() { s.Busy = true }, func() { s.Assigned = false }, func() { s.Execution = uuid.New() }, func() { s.Continuable = uuid.New() }, func() { who.Grant = uuid.New() }, func() { req.Topics = []string{"other"} }, func() { b.PolicyVersion = "2" }} {
		before := digest()
		change()
		if digest() == before {
			t.Fatal("stale scope reused")
		}
	}
}
func TestReaderRejectsOwnershipDrift(t *testing.T) {
	h := fixtureHub(t)
	call := func(action string, q remote.Request) (remote.Response, error) {
		r, err := h.call(action, q)
		if action == "context" && q.Kind == "" && h.reads%2 == 0 {
			r.Assigned = !r.Assigned
		}
		return r, err
	}
	_, err := readPack(packRequest{Key: "OLD-17", Mode: "pointer"}, h.project, projectAccess{}, call)
	if err == nil || packFailure(err).Code != "source_changed" {
		t.Fatal(err)
	}
}
