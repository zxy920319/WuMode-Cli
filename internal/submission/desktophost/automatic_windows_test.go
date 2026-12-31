package desktophost

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/submission"
	"strings"
	"testing"
	"time"
)

func TestNativeTurnsAcrossConversations(t *testing.T) {
	seen := recent{}
	for range 2 {
		s, turn := uuid.New(), uuid.New()
		at := time.Now()
		raw, _ := json.Marshal(map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": s, "turn_id": turn, "prompt": "example"})
		c, _ := submission.ReadCodex(strings.NewReader(string(raw)))
		o := observation{Session: s, Turn: turn, Witness: c.Witness(), Chain: true, Foreground: true, Window: submission.Window{Handle: 5}}
		call := func(method string, args any) (json.RawMessage, bool) {
			if args.(map[string]any)["threadId"] != s {
				t.Fatal("wrong thread")
			}
			if method == "thread/read" {
				v, _ := json.Marshal(map[string]any{"thread": map[string]any{"id": s, "sessionId": s}})
				return v, true
			}
			if method != "thread/items/list" || args.(map[string]any)["turnId"] != turn {
				t.Fatal("unexpected lookup")
			}
			item := map[string]any{"type": "userMessage", "id": "i", "clientId": "local", "content": []any{map[string]string{"type": "text", "text": "example"}}}
			v, _ := json.Marshal(map[string]any{"data": []any{map[string]any{"startedAtMs": at.UnixMilli(), "turnId": turn, "item": item}}})
			return v, true
		}
		got, ok := confirm(call, o, at, func() bool { return true })
		if !ok || got.Session != s || !seen.accept(got, time.Now()) || seen.accept(got, time.Now()) {
			t.Fatal("expected one delivery")
		}
		if _, ok := confirm(call, o, at, func() bool { return false }); ok {
			t.Fatal("lost focus")
		}
		o.Chain = false
		if _, ok := confirm(nil, o, at, func() bool { return true }); ok {
			t.Fatal("bad owner")
		}
		if seen.accept(got, at.Add(24*time.Hour)) || len(seen) != 0 {
			t.Fatal("stale replay")
		}
	}
}
