package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDiscoveryNotice(t *testing.T) {
	id := uuid.New()
	source := "https://old.test"
	n := moveNotice{Source: source, Request: id, Until: time.Now().Add(time.Hour), Origins: []string{"https://one.test", "https://two.test"}}
	check := func(valid bool) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"move_notice": n})
		_, e := validateNotice(raw, source, id)
		if valid != (e == nil) {
			t.Fatal("notice validation")
		}
	}
	check(true)
	n.Request = uuid.New()
	check(false)
	n.Request = id
	n.Source = "https://fake.test"
	check(false)
	n.Source = source
	n.Until = time.Now().Add(-time.Hour)
	check(false)
	n.Until = time.Now().Add(time.Hour)
	n.Origins = []string{"https://user@unsafe.test"}
	check(false)
}
