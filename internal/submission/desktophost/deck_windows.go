package desktophost

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

func sendToDeck(p *submission.Panel, got submission.Local, after uint64) bool {
	output.Lock()
	defer output.Unlock()
	w := foreground(nil)
	live, n := p.Check(w, time.Now())
	if n <= after {
		return false
	}
	text := got.TextIfCurrent(live, time.Now())
	if text == "" {
		return false
	}
	// This is a private pipe frame, never a serializable log/event or Hub DTO.
	err := json.NewEncoder(os.Stdout).Encode(struct {
		Type   string           `json:"type"`
		Event  submission.Event `json:"event"`
		Window uintptr          `json:"hwnd"`
		Text   string           `json:"text"`
	}{"submit", got.Event, w.Handle, text})
	return err == nil
}

func watchDeck(p *submission.Panel) {
	var last string
	for range time.Tick(60 * time.Millisecond) {
		w := foreground(nil)
		var b submission.Binding
		if inDeck() {
			p.Suspend(0, time.Now())
		} else {
			b, _ = p.Check(w, time.Now())
		}
		if b.TargetRef != "" || last != "" {
			emit(map[string]any{"type": "lease", "hwnd": w.Handle, "target_ref": b.TargetRef, "at_ms": time.Now().UnixMilli()})
			last = b.TargetRef
		}
	}
}
