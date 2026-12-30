package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestRecoveryDecisions(t *testing.T) {
	for _, tc := range []struct {
		err          error
		op, code     string
		retry, write bool
	}{
		{errCredentialInactive, "status", "credential_inactive", false, false},
		{errDenied, "memory.preferences", "preferences_unavailable", false, false},
		{coreHTTPError(403), "ticket create", "access_denied", false, true},
		{coreHTTPError(409), "ticket edit", "conflict", false, true},
		{quotaDelay(2973), "manage", "rate_limited", false, true},
		{errCoreConnection, "business", "write_unknown", false, true},
		{errCoreConnection, "overview", "offline", true, false},
		{errReadback, "combo save", "write_unknown", false, true},
		{confirmationRequired{"sensitive"}, "ticket move", "confirmation_required", false, true},
		{invalid, "ticket create", "invalid_input", false, false},
	} {
		d := recoveryFor(tc.op, fmt.Errorf("private: %w", tc.err), tc.write)
		if d.Operation != tc.op || d.Code != tc.code || d.Next == "" || d.Retryable != tc.retry || strings.Contains(string(wireJSON(d)), "private") || strings.Contains(string(wireJSON(d)), "sensitive") {
			t.Fatal(d)
		}
		if d.Code == "rate_limited" && d.RetryAfter != 2973 {
			t.Fatal(d)
		}
	}
}

func TestDailyAgenda(t *testing.T) {
	s := newDailyRig(t)
	rows := []any{}
	for i := range 31 {
		rows = append(rows, map[string]any{"Title": fmt.Sprint(i), "Status": "pending", "Version": 1234567890123456789, "AllDay": true})
	}
	s.handler = func(req remote.Request) (remote.Response, error) {
		if req.Kind != "business" || !bytes.Contains(req.Task, []byte("calendar.personal.agenda")) || !bytes.Contains(req.Task, []byte("2026-02-01")) {
			t.Fatal(req)
		}
		r := s.reply
		r.Context = wireJSON(map[string]any{"rows": rows})
		return r, nil
	}
	if _, err := s.d.execute("calendar agenda", []string{"2026-02-30"}, nil); !errors.Is(err, invalid) {
		t.Fatal(err)
	}
	v, err := s.d.execute("calendar agenda", []string{"2026-02-01", "1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	var basis string
	for i := 1; i <= 3; i++ {
		var out bytes.Buffer
		if err = agendaPage(wireJSON(v), i, &out); err != nil {
			t.Fatal(err)
		}
		var result struct {
			Context struct {
				Rows struct {
					Columns     []string
					Rows        [][]string
					Basis       string
					Total, Page int
					Next        int `json:"next_page"`
				}
			}
		}
		if json.Unmarshal(out.Bytes(), &result) != nil || !strings.Contains(out.String(), "1234567890123456789") {
			t.Fatal(out.String())
		}
		p := result.Context.Rows
		if len(p.Columns) != 1 || p.Columns[0] != "Title" || p.Page != i || p.Total != 31 || i < 3 && p.Next != i+1 || i == 3 && p.Next != 0 || i > 1 && basis != p.Basis {
			t.Fatal(p)
		}
		basis = p.Basis
		for _, row := range p.Rows {
			if row[0] != fmt.Sprint(len(all)) {
				t.Fatal(row)
			}
			all = append(all, row[0])
		}
	}
	if len(all) != 31 || len(s.writes) != 0 {
		t.Fatal(all)
	}
}
