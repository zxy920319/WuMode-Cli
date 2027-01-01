package main

import (
	"bytes"
	"encoding/json"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"strings"
	"testing"
)

func TestBatchRead(t *testing.T) {
	for _, fail := range []string{"", "offline", "revoke", "device", "cross"} {
		h := fixtureHub(t)
		h.failure = fail
		long := strings.Repeat("full body ", 200)
		call := func(action string, q remote.Request) (remote.Response, error) {
			if action == "overview" {
				return remote.Response{Device: h.device, Session: h.session, Context: wireJSON(briefProject{h.project, "Example", "OLD"})}, nil
			}
			if action == "context" {
				if q.TicketKey == "OLD-676" {
					return remote.Response{}, coreHTTPError(403)
				}
				if q.TicketKey != "OLD-677" {
					t.Fatal(q)
				}
				q.TicketKey = "OLD-17"
				r, e := h.call(action, q)
				var v packView
				if json.Unmarshal(r.Context, &v) != nil {
					t.Fatal("decode")
				}
				v.Ticket.Definition.Description = long
				r.Context = wireJSON(v)
				r.TicketKey = "OLD-677"
				return r, e
			}
			return h.call(action, q)
		}
		var out bytes.Buffer
		err := batchBrief(h.project, projectAccess{}, call, []string{"676", "677"}, &out)
		if fail == "revoke" || fail == "offline" {
			if err == nil || out.Len() != 0 {
				t.Fatal(fail)
			}
			continue
		}
		if err != packExit(7) || !strings.Contains(out.String(), "Read denied") || strings.Contains(out.String(), long) != (fail == "") {
			t.Fatal(fail, err, out.String())
		}
	}
}
