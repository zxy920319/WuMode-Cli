package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestFormatViews(t *testing.T) {
	raw := []byte(`{"row_version":9007199254740993,"context":{"Recent":["secret"],"TicketKeys":{},"reason":"denied","owner_required":true,"next":"read","missing":["evidence"],"conflict":true}}`)
	var b bytes.Buffer
	if err := renderView("compact", "overview", raw, nil, &b); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"9007199254740993", "denied", "owner_required", "next", "evidence", "conflict", "expand"} {
		if !strings.Contains(b.String(), key) {
			t.Fatal(b.String())
		}
	}
	if strings.Contains(b.String(), "secret") {
		t.Fatal(b.String())
	}
	b.Reset()
	if err := renderView("human", "overview", raw, nil, &b); err != nil || !json.Valid(b.Bytes()) || !strings.Contains(b.String(), "\n  ") {
		t.Fatal(err)
	}
	b.Reset()
	if err := renderView("compact", "compile-context", raw, packExit(7), &b); err != packExit(7) || !bytes.Equal(raw, b.Bytes()) {
		t.Fatal(err)
	}
	b.Reset()
	if err := renderView("debug", "context", raw, errors.New("secret"), &b); err == nil || strings.Contains(b.String()+err.Error(), "secret") {
		t.Fatal(err)
	}
	for _, cmd := range []string{"--format compact claim", "--format xml context", "--format debug manage", "--format human start"} {
		if err := run(strings.Fields(cmd), "", "", nil, &b); err == nil {
			t.Fatal(cmd)
		}
	}
	var plain, explicit bytes.Buffer
	for i, buf := range []*bytes.Buffer{&plain, &explicit} {
		args := []string{"compile-context", "--help"}
		if i == 1 {
			args = append([]string{"--format", "json"}, args...)
		}
		if err := run(args, "", "", nil, buf); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(plain.Bytes(), explicit.Bytes()) {
		t.Fatal("json changed")
	}
}
