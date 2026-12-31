package desktophost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/submission"
)

type localReader struct {
	in  io.WriteCloser
	out *bufio.Scanner
	seq int
}

func (r *localReader) call(method string, params any) (json.RawMessage, bool) {
	r.seq++
	req := map[string]any{"method": method, "params": params, "id": r.seq}
	if json.NewEncoder(r.in).Encode(req) != nil {
		if deck {
			os.Exit(1)
		}
		return nil, false
	}
	for r.out.Scan() {
		var response struct {
			ID     int
			Result json.RawMessage
		}
		if json.Unmarshal(r.out.Bytes(), &response) == nil && response.ID == r.seq {
			return response.Result, response.Result != nil
		}
	}
	if deck {
		os.Exit(1)
	}
	return nil, false
}

func experiment(name *uint16, production bool) bool {
	var input struct {
		Session uuid.UUID
		Runtime string
	}
	if json.NewDecoder(os.Stdin).Decode(&input) != nil || (!production && input.Session == uuid.Nil) {
		return false
	}
	path := strings.ToLower(filepath.Clean(input.Runtime))
	if !filepath.IsAbs(path) || !strings.HasPrefix(path, strings.ToLower(os.Getenv("ProgramFiles"))+`\windowsapps\openai.codex_`) || !strings.HasSuffix(path, `__2p2nqsd0c76g0\app\resources\codex.exe`) {
		return false
	}
	var startup *time.Timer
	if production {
		startup = time.AfterFunc(15*time.Second, func() { os.Exit(1) })
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); os.Exit(0) }()
	}
	cmd := exec.Command(input.Runtime, "app-server")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	w, e := cmd.StdinPipe()
	if e != nil {
		return false
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return false
	}
	if cmd.Start() != nil {
		return false
	}
	defer func() { w.Close(); _ = cmd.Wait() }()
	r := &localReader{in: w, out: bufio.NewScanner(out)}
	r.out.Buffer(nil, 3<<20)
	if _, ok := r.call("initialize", map[string]any{"clientInfo": map[string]string{"name": "waza_local", "title": "Waza", "version": "0.1.0"}, "capabilities": map[string]bool{"experimentalApi": true}}); !ok {
		return false
	}
	if _, err := io.WriteString(w, "{\"method\":\"initialized\"}\n"); err != nil {
		return false
	}
	if production {
		startup.Stop()
		return automatic(name, r)
	}
	meta, ok := r.call("thread/read", map[string]any{"threadId": input.Session, "includeTurns": false})
	var info struct {
		Thread struct {
			ID, SessionID  uuid.UUID
			Cwd            string
			ParentThreadID *string
		}
	}
	cwd, _ := os.Getwd()
	if !ok || json.Unmarshal(meta, &info) != nil || info.Thread.ID != input.Session || info.Thread.SessionID != input.Session || info.Thread.ParentThreadID != nil || !strings.EqualFold(filepath.Clean(info.Thread.Cwd), cwd) {
		diagnostic("lab root mismatch")
		return false
	}
	p := submission.NewPanel(input.Session)
	if servePanel(p) != nil {
		return false
	}
	var busy atomic.Bool
	seen := map[uuid.UUID]bool{}
	return listen(name, func(o observation) {
		if o.Reason != "" || o.Session != input.Session || !o.Chain || !o.Foreground {
			diagnostic("drop: source or session")
			return
		}
		if !busy.CompareAndSwap(false, true) {
			diagnostic("drop: busy")
			return
		}
		now := time.Now()
		binding, seq := p.Check(foreground(nil), time.Now())
		if binding.TargetRef == "" {
			busy.Store(false)
			diagnostic("drop: no activation")
			return
		}
		go func() {
			defer busy.Store(false)
			verify(r, p, binding, seq, o, now, seen)
		}()
	}, production)
}

// The named pipe carries only a closed fixture discriminator and its newline
// style. Never include a prompt, even for this opt-in experiment.
func (o observation) candidate() (submission.Candidate, string) {
	if o.Fixture < 1 || o.Fixture > 3 {
		return submission.Candidate{}, "invalid_fixture"
	}
	s := []string{"WAZA43-A", "WAZA43-B", "WAZA43-A\nWAZA43-B"}[o.Fixture-1]
	if o.FinalLF {
		s += "\n"
	}
	if o.CRLF {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	raw, _ := json.Marshal(map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": o.Session, "turn_id": o.Turn, "prompt": s})
	return submission.ReadCodex(bytes.NewReader(raw))
}
func verify(r *localReader, p *submission.Panel, b submission.Binding, seq uint64, o observation, at time.Time, seen map[uuid.UUID]bool) {
	var why string
	witness := o.Witness
	if !deck {
		c, err := o.candidate()
		if err != "" {
			return
		}
		witness = c.Witness()
	}
	var v submission.Candidate
	for _, delay := range []time.Duration{0, 60, 130, 260, 400, 480} {
		time.Sleep(delay * time.Millisecond)
		if live, _ := p.Check(foreground(nil), time.Now()); live != b {
			diagnostic("drop: activation changed")
			return
		}
		result, ok := r.call("thread/items/list", map[string]any{"threadId": o.Session, "turnId": o.Turn, "limit": 6, "sortDirection": "desc", "deferImages": true, "deferOutput": map[string]bool{"commandExecution": true, "mcpToolCall": true}})
		if !ok {
			diagnostic("drop: local source unavailable")
			return
		}
		v, why = witness.CheckTurn(bytes.NewReader(result), at, time.Now())
		if why != "item_unavailable" {
			break
		}
	}
	if why != "" {
		diagnostic("drop:", why)
		return
	}
	// Wait for a new frame from the same activation, never from a replacement.
	for time.Since(at) < 500*time.Millisecond {
		live, n := p.Check(foreground(nil), time.Now())
		if live != b || n > seq {
			break
		}
		time.Sleep(8 * time.Millisecond)
	}
	ready := make(chan submission.Local, 1)
	if result := v.TryPublish(submission.Desktop, b, at, time.Now(), ready); result != "published" {
		diagnostic("drop:", result)
		return
	}
	got := <-ready
	consume := func() bool {
		live, n := p.Check(foreground(nil), time.Now())
		if live != b || n <= seq || got.TextIfCurrent(live, time.Now()) == "" || seen[got.Submission] {
			return false
		}
		seen[got.Submission] = true
		return true
	}
	accepted := consume()
	duplicate := consume()
	fmt.Printf("local_matcher_ready=%t replay_accepted=%t hook_to_check_ms=%d native_age_ms=%d deck_delivery=false\n", accepted, duplicate, time.Since(at).Milliseconds(), time.Since(got.SubmittedAt).Milliseconds())
}
