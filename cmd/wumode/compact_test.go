package main

import (
	"bytes"
	"encoding/json"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"reflect"
	"strings"
	"testing"
)

func TestCompactPack(t *testing.T) {
	id := "10000000-0000-4000-8000-000000000001"
	ref := pack.SourceRef{Source: "hub", ObjectID: id, Version: "3", Locator: "ancestor/" + id + "/goal"}
	in := pack.Input{TicketKey: "DEMO-17", Basis: pack.Basis{ProjectID: id, TicketID: id, SnapshotID: id, RowVersion: 3, State: "todo"}, Missing: []pack.Gap{{Kind: "receipt", Reason: "unknown"}}, Conflicts: []pack.Gap{{Kind: "facts", Reason: "changed"}}, Blocks: []pack.Block{{ID: ref.Locator, Kind: "goal", Required: true, Authority: "requirement", Text: strings.Repeat("长", 140), Refs: []pack.SourceRef{ref}}}}
	r, err := pack.Compile(in, pack.Options{Budget: 32000, Mode: "preview"})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writePack(compactPackWriter{&b}, r, nil); err != packExit(7) {
		t.Fatal(err)
	}
	var got struct {
		Sources               [][3]string
		Rows                  [][]json.RawMessage
		Shortened             []int
		Missing, Conflicts    []pack.Gap
		Restrictions, Omitted []string
		Status                string
	}
	if json.Unmarshal(b.Bytes(), &got) != nil || len(got.Shortened) != 1 || got.Status != r.Status || !reflect.DeepEqual(got.Missing, r.Missing) || !reflect.DeepEqual(got.Conflicts, r.Conflicts) || !reflect.DeepEqual(got.Omitted, r.Omitted) || !reflect.DeepEqual(got.Restrictions, r.Restrictions) {
		t.Fatal(b.String())
	}
	if got.Sources[0] != [3]string{"hub", id, "3"} || string(got.Rows[0][0]) != `"requirement"` || string(got.Rows[0][2]) != `[[0,"ancestor/{id}/goal"]]` || strings.Contains(b.String(), "content_id") {
		t.Fatal(b.String())
	}
	b.Reset()
	if err := writePack(compactPackWriter{&b}, pack.Result{}, pack.Fail("budget_required")); err != packExit(5) || !strings.Contains(b.String(), "increase_budget") {
		t.Fatal(err)
	}
}
