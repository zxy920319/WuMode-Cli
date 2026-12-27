package main

import (
	"fmt"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestReviewInput(t *testing.T) {
	id, ticket, key := uuid.New(), uuid.New(), uuid.New()
	raw := fmt.Sprintf(`{"request_id":"%s","input":{"ID":"%s","TicketID":"%s","RetroKind":"failure","Title":"Review","Body":"Outcome","Version":2}}`, key, id, ticket)
	v, k, err := parseReview("revise", []byte(raw))
	if err != nil || k != key || v.ID != id || v.TicketID != ticket {
		t.Fatal(err)
	}
	for _, test := range []struct{ action, body string }{
		{"create", raw}, {"get", raw}, {"revise", strings.Replace(raw, "failure", "approved", 1)}, {"revise", strings.Replace(raw, "Version", "Revision", 1)},
		{"revise", strings.Replace(raw, `"Version"`, `"version":2,"Version"`, 1)}, {"revise", strings.Replace(raw, "TicketID", "Actor", 1)},
		{"get", `{"input":{}}`}, {"get", fmt.Sprintf(`{"input":{"ID":"%s","TicketID":"%s"}}`, id, ticket)},
	} {
		if _, _, err := parseReview(test.action, []byte(test.body)); err == nil {
			t.Fatal(test)
		}
	}
}
