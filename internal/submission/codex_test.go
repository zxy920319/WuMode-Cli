package submission

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const sample = `{"hook_event_name":"UserPromptSubmit","session_id":"00112233-4455-4677-8899-aabbccddeeff","turn_id":"11112233-4455-4677-8899-aabbccddeeff","prompt":"synthetic\n  body","target_ref":"ignored","source":"codex-desktop"}`

func TestNativeInput(t *testing.T) {
	for _, bad := range []string{"SessionStart", "PreModelRequest", "Interrupt", "PostToolUse", "heartbeat", "Stop", "assistant", "paste", "newline"} {
		if _, why := ReadCodex(strings.NewReader(strings.Replace(sample, "UserPromptSubmit", bad, 1))); why != "not_user_submit" {
			t.Fatal(bad)
		}
	}
	for _, raw := range []string{sample + sample, strings.Repeat("x", 2<<20+1), strings.Replace(sample, "session_id", "missing", 1), strings.Replace(sample, "turn_id", "missing", 1), strings.Replace(sample, "prompt", "missing", 1), strings.Replace(sample, "{", `{"agent_id":"child",`, 1)} {
		if _, why := ReadCodex(strings.NewReader(raw)); why == "" {
			t.Fatal("accepted invalid hook")
		}
	}
}

func TestLocalOnly(t *testing.T) {
	c, why := ReadCodex(strings.NewReader(sample))
	if why != "" {
		t.Fatal(why)
	}
	now := time.Now()
	b := Binding{Desktop, c.session, "window-generation", now.Add(-time.Second), now.Add(time.Minute)}
	if c.TryPublish(Desktop, b, now, now, nil) != "uncorroborated" {
		t.Fatal("hook alone")
	}
	c, why = c.Corroborate(strings.NewReader(notification(now)))
	if why != "" {
		t.Fatal(why)
	}
	ch := make(chan Local, 1)
	if c.TryPublish(Desktop, b, now, now, nil) != "receiver_unavailable" || c.TryPublish(CLI, b, now, now, ch) != "target_unverified" || c.TryPublish(Desktop, b, now, now.Add(MaxAge), ch) != "expired" {
		t.Fatal("invalid source, age or receiver")
	}
	other := b
	other.Session = uuid.New()
	if c.TryPublish(Desktop, other, now, now, ch) != "target_unverified" {
		t.Fatal("wrong session")
	}
	for range 2 {
		if c.TryPublish(Desktop, b, now, now, ch) != "published" || c.TryPublish(Desktop, b, now, now, ch) != "receiver_unavailable" {
			t.Fatal("nonblocking delivery")
		}
		got := <-ch
		if got.TextIfCurrent(b, now) != "synthetic\n  body" || got.Submission != c.item || got.Session != c.session || got.Version != 1 || got.Source != Desktop || got.TargetRef != b.TargetRef || got.SubmittedAt.UnixMilli() != now.UnixMilli() || !got.Current(b, now) {
			t.Fatal("event mismatch")
		}
		data, err := json.Marshal(got)
		if err != nil || strings.Contains(string(data)+fmt.Sprintf("%v %#v", got, got), "synthetic") {
			t.Fatal("leaked text")
		}
	}
}
