package submission

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPanelRevocation(t *testing.T) {
	now := time.Now()
	w := Window{1, 2, 3}
	for _, change := range []string{"hidden", "hwnd", "pid", "reuse", "gap", "reordered", "sleep", "revoked", "lease"} {
		t.Run(change, func(t *testing.T) {
			p := NewPanel(uuid.New())
			if p.Pulse(1, w, true, false, now) {
				t.Fatal("automatic binding")
			}
			if !p.Pulse(2, w, true, true, now) {
				t.Fatal("mark failed")
			}
			b, _ := p.Check(w, now)
			if b.TargetRef == "" {
				t.Fatal("binding missing")
			}
			switch change {
			case "hidden":
				p.Pulse(3, w, false, false, now)
			case "hwnd":
				p.Check(Window{9, 2, 3}, now)
			case "pid":
				p.Check(Window{1, 9, 3}, now)
			case "reuse":
				p.Check(Window{1, 2, 9}, now)
			case "gap":
				p.Pulse(4, w, true, false, now)
			case "reordered":
				p.Pulse(1, w, true, false, now)
			case "sleep":
				p.Check(w, now.Add(FrameTimeout))
			case "revoked":
				p.Revoke()
			case "lease":
				p.Check(w, b.Expires)
			}
			if returned, _ := p.Check(w, now); returned.TargetRef != "" {
				t.Fatal("old activation resurrected")
			}
			if p.Pulse(5, w, true, false, now) {
				t.Fatal("return reactivated")
			}
			if !p.Pulse(6, w, true, true, now) {
				t.Fatal("could not rearm")
			}
			if current, _ := p.Check(w, now); current.TargetRef == b.TargetRef {
				t.Fatal("generation reused")
			}
		})
	}
}
func TestHookBoundTurn(t *testing.T) {
	c, _ := ReadCodex(strings.NewReader(sample))
	now := time.Now()
	entry := fmt.Sprintf(`{"turnId":"%s","startedAtMs":%d,"item":{"id":"native-1","type":"userMessage","clientId":"opaque","content":[{"type":"text","text":"synthetic\n  body"}]}}`, c.turn, now.UnixMilli())
	check := func(row string, at time.Time) (Candidate, string) {
		return c.CheckTurn(strings.NewReader(`{"data":[`+row+`]}`), at, at)
	}
	native, _ := c.Corroborate(strings.NewReader(notification(now)))
	live, why := check(entry, now)
	if why != "" || native.item != live.item || native.item == uuid.Nil {
		t.Fatal("unstable item")
	}
	if _, why = check(entry+","+entry, now); why != "ambiguous" {
		t.Fatal("ambiguity")
	}
	for _, bad := range []string{
		strings.Replace(entry, "synthetic", "other", 1),
		strings.Replace(entry, c.turn.String(), uuid.NewString(), 1),
		strings.Replace(entry, "opaque", "", 1),
		strings.Replace(entry, "userMessage", "agentMessage", 1),
	} {
		if _, why = check(bad, now); why == "" {
			t.Fatal("unexpected match")
		}
	}
	if _, why = check(entry, now.Add(MaxAge)); why == "" {
		t.Fatal("history accepted")
	}
}

func TestDeckTransfer(t *testing.T) {
	now := time.Now()
	w := Window{1, 2, 3}
	for _, cancel := range []bool{false, true} {
		p := NewPanel(uuid.New())
		p.Pulse(1, w, true, true, now)
		first, _ := p.Check(w, now)
		p.Suspend(2, now)
		if b, _ := p.Check(w, now); b.TargetRef != "" {
			t.Fatal("visible during focus transfer")
		}
		if cancel {
			p.Pulse(3, Window{}, false, false, now)
		} else {
			p.Suspend(3, now)
		}
		p.Pulse(4, w, true, false, now.Add(time.Millisecond))
		b, _ := p.Check(w, now.Add(time.Millisecond))
		if cancel != (b.TargetRef == "") || b.TargetRef == first.TargetRef {
			t.Fatal("unsafe reactivation")
		}
	}
}
