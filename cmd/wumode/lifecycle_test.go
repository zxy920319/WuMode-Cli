package main

import (
	"testing"

	"github.com/google/uuid"
)

func TestBareStartIsNotLifecycle(t *testing.T) {
	if _, err := parseLifecycle([]string{"start"}); err == nil {
		t.Fatal("bare start was accepted as a ticket lifecycle command")
	}
	if ticketLifecycle([]string{"start"}) {
		t.Fatal("bare start must stay a Hub JSON remote action")
	}
	for _, args := range [][]string{{"take"}, {"note"}, {"done"}, {"start", "WI-1"}, {"take", "WI-1"}, {"note", "WI-1", "progress"}, {"done", "WI-1"}} {
		if !ticketLifecycle(args) {
			t.Fatalf("%v should use ticket lifecycle", args)
		}
	}
	for _, name := range []string{"take", "note", "done"} {
		if _, err := parseLifecycle([]string{name}); err == nil {
			t.Fatalf("bare %s was accepted as a ticket lifecycle command", name)
		}
	}
}

func TestParseLifecycleExactKeyAndRejectsTitle(t *testing.T) {
	got, err := parseLifecycle([]string{"start", "wi-123"})
	if err != nil || got.Key != "WI-123" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err = parseLifecycle([]string{"start", "Desktop login"}); err == nil {
		t.Fatal("accepted a title as a ticket key")
	}
	got, err = parseLifecycle([]string{"start", "--new", "Desktop login"})
	if err != nil || got.Title != "Desktop login" || got.Key != "" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestParseTakeRequiresConfirmWithFrom(t *testing.T) {
	id := uuid.NewString()
	if _, err := parseLifecycle([]string{"take", "WI-1", "--from", id}); err == nil {
		t.Fatal("take --from without --confirm succeeded")
	}
	got, err := parseLifecycle([]string{"take", "WI-1", "--from", id, "--confirm"})
	if err != nil || !got.Confirm || got.From.String() != id {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestParseDoneEvidenceAndPullURL(t *testing.T) {
	got, err := parseLifecycle([]string{"done", "WI-9", "--check", "--evidence", "AC-1=passed", "--pr", "https://github.com/example/demo/pull/12", "--head", "abc", "--result", "def"})
	if err != nil || !got.Check || got.Evidence["AC-1"] != "passed" || got.PR != 12 || got.Head != "abc" || got.Result != "def" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestMissingCompletionDoesNotInventEvidence(t *testing.T) {
	view := ticketView{}
	view.Requirements.Ticket.Type = "code"
	view.Requirements.Ticket.Gate = "merged"
	view.Requirements.Ticket.Definition.Goal = "ship it"
	view.Requirements.Ticket.Definition.Acceptance = []struct {
		ID       string `json:"id"`
		Required bool   `json:"required"`
		Text     string `json:"text"`
	}{{ID: "AC-1", Required: true, Text: "works"}}
	missing := missingCompletion(view, lifecycleFlags{Evidence: map[string]string{}})
	if len(missing) != 6 || missing[5] != "merge.pr" {
		t.Fatalf("missing=%v", missing)
	}
}
