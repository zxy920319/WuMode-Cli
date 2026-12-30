package main

import (
	"bytes"
	"encoding/json"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"testing"
)

func TestDescribeContracts(t *testing.T) {
	for _, op := range []string{"ticket.create", "board.context", "board.overview", "board.stream", "compile-context", "assistant.take", "board.context-facts", "bad.legacy", "manage"} {
		var out bytes.Buffer
		if err := run([]string{"describe", op, "--schema"}, "", "", nil, &out); err != nil {
			t.Fatal(err)
		}
		var d map[string]json.RawMessage
		if json.Unmarshal(out.Bytes(), &d) != nil {
			t.Fatal(op)
		}
		raw := d["stdin_example"]
		switch op {
		case "compile-context":
			if _, err := parsePackRequest(bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
		case "board.stream":
			if _, err := businessRequest([]string{op}, bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
		case "ticket.create", "board.context", "board.overview":
			var r remote.Request
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&r); err != nil {
				t.Fatal(err)
			}
		default:
			if raw != nil || d["stdin_schema"] != nil {
				t.Fatal(op)
			}
			continue
		}
		if d["stdin_schema"] == nil || d["schema_id"] == nil || d["effect"] == nil || d["retry"] == nil || d["readback"] == nil {
			t.Fatal(op)
		}
	}
}
