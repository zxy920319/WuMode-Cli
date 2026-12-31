package desktophost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zxy920319/WuMode-Cli/internal/submission"
	"golang.org/x/sys/windows"
)

// A Deck child writes to its parent's anonymous pipe only. No shell/file
// fallback. Verify the direct parent, both pipe creators and image lifetime.
// This protects against accidental shell redirection, not a hostile local OS.
func deckPipes() bool {
	parent := uint32(os.Getppid())
	path, born := image(parent)
	if born == 0 || !strings.EqualFold(filepath.Base(path), "WuMode.exe") {
		return false
	}
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		h := windows.Handle(f.Fd())
		if kind, err := windows.GetFileType(h); err != nil || kind != windows.FILE_TYPE_PIPE {
			return false
		}
		var pid uint32
		if windows.GetNamedPipeServerProcessId(h, &pid) != nil || pid != parent {
			return false
		}
	}
	return true
}

var output sync.Mutex
var deck bool

func diagnostic(args ...any) {
	if !deck {
		fmt.Println(args...)
	}
}

func emit(data any) {
	output.Lock()
	defer output.Unlock()
	if json.NewEncoder(os.Stdout).Encode(data) != nil {
		os.Exit(0)
	}
}

// A live hook identifies one turn. Never use a previous conversation or
// a window title as the source, and never query for unsolicited turns.
type lookup func(string, any) (json.RawMessage, bool)

func confirm(call lookup, o observation, at time.Time, current func() bool) (submission.Local, bool) {
	var zero submission.Local
	if !o.Chain || !o.Foreground || o.Window.Handle == 0 || o.Session == uuid.Nil || o.Turn == uuid.Nil ||
		o.Witness.Session != o.Session || o.Witness.Turn != o.Turn || o.Fixture != 0 || !current() {
		return zero, false
	}
	meta, ok := call("thread/read", map[string]any{"threadId": o.Session, "includeTurns": false})
	var info struct {
		Thread struct {
			ID, SessionID  uuid.UUID
			ParentThreadID *string
		}
	}
	if !ok || json.Unmarshal(meta, &info) != nil || info.Thread.ID != o.Session || info.Thread.SessionID != o.Session || info.Thread.ParentThreadID != nil {
		return zero, false
	}
	for _, delay := range []time.Duration{0, 60, 130, 260, 400, 480} {
		time.Sleep(delay * time.Millisecond)
		if !current() || time.Since(at) >= submission.MaxAge {
			break
		}
		raw, ok := call("thread/items/list", map[string]any{"threadId": o.Session, "turnId": o.Turn, "limit": 6, "sortDirection": "desc", "deferImages": true, "deferOutput": map[string]bool{"commandExecution": true, "mcpToolCall": true}})
		if !ok {
			continue
		}
		c, why := o.Witness.CheckTurn(bytes.NewReader(raw), at, time.Now())
		if why == "item_unavailable" {
			continue
		}
		if why != "" || !current() {
			break
		}
		// The native item can precede receipt of the async hook by up to
		// one second. CheckTurn enforces the corresponding timestamp bound.
		b := submission.Binding{Source: submission.Desktop, Session: o.Session, TargetRef: uuid.NewString(), Since: at.Add(-time.Second), Expires: at.Add(submission.MaxAge)}
		ready := make(chan submission.Local, 1)
		if c.TryPublish(submission.Desktop, b, at, time.Now(), ready) != "published" {
			break
		}
		return <-ready, true
	}
	return zero, false
}

type recent map[uuid.UUID]time.Time

func (r recent) accept(v submission.Local, now time.Time) bool {
	for k, t := range r {
		if now.Sub(t) >= submission.MaxAge {
			delete(r, k)
		}
	}
	if _, seen := r[v.Submission]; seen || now.Before(v.SubmittedAt) || now.Sub(v.SubmittedAt) >= submission.MaxAge {
		return false
	}
	r[v.Submission] = v.SubmittedAt
	return true
}

func automatic(name *uint16, r *localReader) bool {
	var busy atomic.Bool
	var leaseMu sync.Mutex
	var generation uint64
	seen := recent{}
	return listen(name, func(o observation) {
		if !busy.CompareAndSwap(false, true) {
			return
		}
		at := time.Now()
		go func() {
			defer busy.Store(false)
			// Deck restarts this child on a broken or stalled app-server.
			watchdog := time.AfterFunc(5*time.Second, func() { os.Exit(1) })
			defer watchdog.Stop()
			current := func() bool { return foreground(nil) == o.Window }
			got, ok := confirm(r.call, o, at, current)
			if !ok || !current() || !seen.accept(got, time.Now()) {
				return
			}
			leaseMu.Lock()
			defer leaseMu.Unlock()
			generation++
			gen := generation
			lease := func(ref string) {
				emit(map[string]any{"type": "lease", "hwnd": o.Window.Handle, "target_ref": ref, "session_ref": got.Session, "at_ms": time.Now().UnixMilli()})
			}
			lease(got.TargetRef)
			emit(map[string]any{"type": "submit", "event": got.Event, "hwnd": o.Window.Handle, "text": got.TextIfCurrent(got.Binding(), time.Now())})
			// Renew only during a potential effect. Idle hosts do no polling.
			go func() {
				ticker := time.NewTicker(60 * time.Millisecond)
				defer ticker.Stop()
				for range ticker.C {
					leaseMu.Lock()
					if generation != gen {
						leaseMu.Unlock()
						return
					}
					if time.Since(at) > 30*time.Second || !current() {
						lease("")
						leaseMu.Unlock()
						return
					}
					lease(got.TargetRef)
					leaseMu.Unlock()
				}
			}()
		}()
	}, true)
}
