package main

import (
	"bufio"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestBriefBinding(t *testing.T) {
	id := uuid.New()
	c, e := scanProjectYAML(bufio.NewScanner(strings.NewReader("project_id: " + id.String() + "\nproject_slug: wumode-hub\nproject_key: AICOLLABORATION")))
	if e != nil || c.ProjectKey != "AICOLLABORATION" {
		t.Fatal(c, e)
	}
	b := slugBinding{Slug: c.Slug, Origin: "https://one", Project: id}
	for _, name := range []string{"", "hub", "wumode-hub"} {
		got, e := briefCheckout(c, name, []slugBinding{b})
		if e != nil || got.ID != id {
			t.Fatal(got, e)
		}
	}
	other := b
	other.Origin = "https://two"
	if _, e := briefCheckout(c, "hub", []slugBinding{b, other}); e != errAmbiguous {
		t.Fatal(e)
	}
	if _, e := briefCheckout(c, "unknown", nil); e != errUnresolved {
		t.Fatal(e)
	}
	a := projectAccess{Device: uuid.New(), Project: id, Origin: b.Origin, Unified: true}
	d := a
	d.Device = uuid.New()
	d.Explicit = true
	for _, pin := range []uuid.UUID{uuid.Nil, d.Device} {
		r, e := pickRoute([]projectAccess{d, a}, id, pin)
		if e != nil || pin == uuid.Nil && r.Device != a.Device || pin != uuid.Nil && r.Device != pin {
			t.Fatal(r, e)
		}
	}
}

func TestExplicitOriginRefresh(t *testing.T) {
	id := uuid.NewString()
	args := []string{"--origin", "https://current.example", "--relink", "--project-id", id, "--expected-project-id", id}
	if _, err := parseInitArgs(args); err != nil {
		t.Fatal(err)
	}
	if _, err := parseInitArgs(args[:5]); err == nil {
		t.Fatal("missing expected identity")
	}
	args[6] = uuid.NewString()
	if _, err := parseInitArgs(args); err == nil {
		t.Fatal("changed project")
	}
}

func TestFirstReadHint(t *testing.T) {
	b, _, e := planEntry([]byte("custom\n"), workflowHint)
	if e != nil || !strings.Contains(string(b), "wumode brief [--project SLUG] NUMBER...") || !strings.Contains(string(b), "wumode work [--project SLUG] NUMBER...") || !strings.HasPrefix(string(b), "custom") || strings.Count(string(b), "\n") > 15 {
		t.Fatal(string(b), e)
	}
	again, _, e := planEntry(b, workflowHint)
	if e != nil || string(b) != string(again) {
		t.Fatal(e)
	}
}
