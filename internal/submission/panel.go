package submission

import (
	"github.com/google/uuid"
	"sync"
	"time"
)

// Panel is a fail-closed, single-session experiment. The host chooses the
// session BEFORE opening the private tab. Neither the tab nor a hook can set it.
// Window is a native window instance, never an identity supplied by JavaScript.
type Window struct {
	Handle  uintptr
	Process uint32
	Born    int64
}

const FrameTimeout = 240 * time.Millisecond

type Panel struct {
	mu      sync.Mutex
	session uuid.UUID
	window  Window
	binding Binding
	seq     uint64
	last    time.Time
	paused  bool
}

// NewPanel must be scoped by the owning host to exactly one thread.
func NewPanel(session uuid.UUID) *Panel { return &Panel{session: session} }

// Pulse is called by the host after it authenticates the tab and checks the
// foreground. Mark is a fresh, physical confirmation inside that very page.
// Dropping a pulse, hiding the page or changing window requires a new mark.
func (p *Panel) Pulse(seq uint64, window Window, visible, mark bool, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paused && window.Handle != 0 && !mark {
		if visible && seq == p.seq+1 && p.current(window, now) {
			p.paused = false
			p.binding.TargetRef = uuid.NewString()
			p.binding.Since = now
		} else {
			p.binding = Binding{}
		}
	}
	if seq <= p.seq {
		p.binding = Binding{}
		return false
	}
	if seq != p.seq+1 || !p.current(window, now) {
		p.binding = Binding{}
	}
	p.seq = seq
	if !visible || window.Handle == 0 || window.Process == 0 || window.Born <= 0 || p.session == uuid.Nil {
		p.binding = Binding{}
		return false
	}
	if mark {
		p.paused = false
		p.window = window
		p.binding = Binding{Desktop, p.session, uuid.NewString(), now, now.Add(5 * time.Minute)}
	}
	p.last = now
	return p.binding.TargetRef != ""
}

func (p *Panel) current(w Window, now time.Time) bool {
	return p.binding.TargetRef != "" && w == p.window && !now.Before(p.last) && now.Sub(p.last) < FrameTimeout && now.Before(p.binding.Expires)
}

// Suspend accepts only a host-verified foreground transfer to the Deck
// parent. Continuity must be demonstrated by the same live tab. No proof is
// usable during the transfer. Return requires a new frame and activation ID.
func (p *Panel) Suspend(seq uint64, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if seq != 0 {
		if seq != p.seq+1 || !p.current(p.window, now) {
			p.binding = Binding{}
		}
		p.seq = seq
		p.last = now
	}
	if !p.current(p.window, now) {
		p.binding = Binding{}
	}
	p.paused = true
}

func (p *Panel) Revoke() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.binding = Binding{}
}

func (p *Panel) Check(w Window, now time.Time) (Binding, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.current(w, now) {
		p.binding = Binding{}
	}
	if p.paused {
		return Binding{}, p.seq
	}
	return p.binding, p.seq
}
