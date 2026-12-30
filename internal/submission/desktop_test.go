package submission

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func notification(at time.Time) string {
	return fmt.Sprintf(`{"method":"item/started","params":{"threadId":"00112233-4455-4677-8899-aabbccddeeff","turnId":"11112233-4455-4677-8899-aabbccddeeff","startedAtMs":%d,"item":{"id":"native-1","type":"userMessage","content":[{"type":"text","text":"synthetic\n  body"}]}}}`, at.UnixMilli())
}

func TestDesktopJoin(t *testing.T) {
	c, _ := ReadCodex(strings.NewReader(sample))
	now := time.Now()
	raw := notification(now)
	for _, pair := range [][2]string{{"item/started", "item/completed"}, {"item/started", "thread/read"}, {"userMessage", "agentMessage"}, {"00112233", "11003322"}, {"11112233", "11112244"}, {"native-1", ""}, {"synthetic", "other"}, {`"type":"text"`, `"type":"image"`}, {`"content":[`, `"content":[{"type":"text","text":"first"},`}} {
		if _, why := c.Corroborate(strings.NewReader(strings.Replace(raw, pair[0], pair[1], 1))); why == "" {
			t.Fatal(pair[0])
		}
	}
	first, _ := c.Corroborate(strings.NewReader(raw))
	replay, _ := c.Corroborate(strings.NewReader(raw))
	steer, _ := c.Corroborate(strings.NewReader(strings.Replace(raw, "native-1", "native-2", 1)))
	if first.item.String() != "de5603d8-7a3d-8dae-bb90-c727a43a545b" || first.item != replay.item || first.item == steer.item {
		t.Fatal("submission identity")
	}
	ch := make(chan Local, 1)
	b := Binding{Desktop, c.session, "window1:thread1:activation1", now.Add(-time.Second), now.Add(time.Minute)}
	for _, at := range []time.Time{now.Add(-MaxAge), now.Add(time.Second), now.Add(-1500 * time.Millisecond)} {
		old, _ := c.Corroborate(strings.NewReader(notification(at)))
		if old.TryPublish(Desktop, b, now, now, ch) != "expired" {
			t.Fatal("stale, future or before binding")
		}
	}
	if first.TryPublish(Desktop, b, now, now, ch) != "published" {
		t.Fatal("delivery")
	}
	got := <-ch
	if got.Current(b, now.Add(MaxAge)) {
		t.Fatal("expired at consumption")
	}
	b.TargetRef = "window1:thread1:activation3"
	if got.Current(b, now) || got.TextIfCurrent(b, now) != "" {
		t.Fatal("returned after navigation")
	}
}
