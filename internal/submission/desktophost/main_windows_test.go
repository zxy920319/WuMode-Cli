package desktophost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"strings"
	"testing"
	"time"
)

func TestFixturesOnly(t *testing.T) {
	s, id := uuid.New(), uuid.New()
	input := func(text, kind string) (observation, bool) {
		b, _ := json.Marshal(map[string]any{"hook_event_name": kind, "session_id": s, "turn_id": id, "prompt": text, "window_id": "untrusted"})
		return inspect(strings.NewReader(string(b)))
	}
	for _, raw := range []string{"private", "WAZA43-A\nprivate", "WAZA43-A ", ""} {
		if _, ok := input(raw, "UserPromptSubmit"); ok {
			t.Fatal("ordinary input captured")
		}
	}
	if _, ok := input("WAZA43-A", "SessionStart"); ok {
		t.Fatal("not a submit")
	}
	for _, text := range []string{"WAZA43-A\n", "WAZA43-A\r\n"} {
		if o, ok := input(text, "UserPromptSubmit"); !ok || o.Fixture != 1 {
			t.Fatal("desktop terminal newline")
		}
	}
	var l ledger
	for i, text := range []string{"WAZA43-A", "WAZA43-B", "WAZA43-A\r\nWAZA43-B"} {
		o, ok := input(text, "UserPromptSubmit")
		if !ok || o.Fixture != i+1 || !o.WindowField {
			t.Fatal("missing diagnostic")
		}
		o.Chain, o.Foreground = true, true
		result := l.summarize(o)
		if !strings.Contains(result, fmt.Sprintf("session=1 repeated_turn=%t", i > 0)) || !strings.Contains(result, "published=false") {
			t.Fatal("incorrect correlation")
		}
		for _, secret := range []string{"WAZA43", s.String(), id.String(), "untrusted"} {
			if strings.Contains(result, secret) {
				t.Fatal("leaked data")
			}
		}
	}
	s = uuid.New()
	o, _ := input("WAZA43-A", "UserPromptSubmit")
	if !strings.Contains(l.summarize(o), "session=2 repeated_turn=false") {
		t.Fatal("wrong session")
	}
}

func TestFixtureRoundTrip(t *testing.T) {
	for _, body := range []string{"WAZA43-A", "WAZA43-B\n", "WAZA43-B\r\n", "WAZA43-A\r\nWAZA43-B\r\n"} {
		id, turn := uuid.New(), uuid.New()
		b, _ := json.Marshal(map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": id, "turn_id": turn, "prompt": body})
		o, ok := inspect(strings.NewReader(string(b)))
		if !ok {
			t.Fatal("fixture dropped")
		}
		c, why := o.candidate()
		if why != "" {
			t.Fatal(why)
		}
		now := time.Now()
		entry, _ := json.Marshal(map[string]any{"data": []any{map[string]any{
			"turnId": turn, "startedAtMs": now.UnixMilli(), "item": map[string]any{"type": "userMessage", "clientId": "local", "id": "msg", "content": []any{map[string]string{"type": "text", "text": body}}},
		}}})
		if _, why = c.CheckTurn(bytes.NewReader(entry), now, now); why != "" {
			t.Fatal("changed fixture input")
		}
	}
}
