// Package submission maps native events to transient local Deck notifications.
// It has no Hub transport, persistent queue, activity journal or hook output.
package submission

import (
	"encoding/json"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Source string

const (
	Desktop Source = "codex-desktop"
	CLI     Source = "codex-cli"
	MaxAge         = 2 * time.Second
)

// Binding is supplied by the trusted local host, never decoded from hook JSON.
// TargetRef identifies a specific live window generation, not a window title.
// The host must withdraw the binding on navigation, focus loss or revocation.
type Binding struct {
	Source         Source
	Session        uuid.UUID
	TargetRef      string
	Since, Expires time.Time
}

// Event is the metadata envelope. Text is borrowed only by the local matcher,
// never included in the serializable record.
type Event struct {
	Version     int       `json:"version"`
	Kind        string    `json:"kind"`
	Source      Source    `json:"source"`
	Session     uuid.UUID `json:"session_ref"`
	Submission  uuid.UUID `json:"submission_id"`
	SubmittedAt time.Time `json:"submitted_at"`
	TargetRef   string    `json:"target_ref"`
	Matching    string    `json:"matching"`
}

type Candidate struct {
	session, turn, item uuid.UUID
	started             time.Time
	text                func() string
}

func (Candidate) String() string   { return "[local prompt]" }
func (Candidate) GoString() string { return "[local prompt]" }

// ReadCodex ignores transcript paths and any window or source claims.
// Only an actual main-thread submission has enough data for local matching.
func ReadCodex(in io.Reader) (Candidate, string) {
	const limit = 2 << 20
	var v struct {
		Event     string `json:"hook_event_name"`
		Session   string `json:"session_id"`
		Turn      string `json:"turn_id"`
		Prompt    string `json:"prompt"`
		Agent     string `json:"agent_id"`
		AgentType string `json:"agent_type"`
	}
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(raw) > limit || !utf8.Valid(raw) || json.Unmarshal(raw, &v) != nil {
		return Candidate{}, "invalid_event"
	}
	if v.Event != "UserPromptSubmit" || v.Agent != "" || v.AgentType != "" {
		return Candidate{}, "not_user_submit"
	}
	session, e1 := uuid.Parse(v.Session)
	turn, e2 := uuid.Parse(v.Turn)
	if e1 != nil || e2 != nil || session == uuid.Nil || turn == uuid.Nil || session.String() != v.Session || turn.String() != v.Turn {
		return Candidate{}, "missing_identity"
	}
	if strings.TrimSpace(v.Prompt) == "" {
		return Candidate{}, "missing_text"
	}
	// A nested struct containing a raw string can expose it through fmt even
	// with an unexported field. Keep only a local accessor to the text.
	text := v.Prompt
	return Candidate{session: session, turn: turn, text: func() string { return text }}, ""
}

// TryPublish must be called from a verified source. observed is the original
// hook receipt time, preserved across retries. A nil or busy receiver drops
// immediately. The receiver must verify the live target again before use.
func (c Candidate) TryPublish(source Source, b Binding, observed, now time.Time, ready chan<- Local) string {
	if source != Desktop && source != CLI || b.Source != source || b.TargetRef == "" || b.Session != c.session || c.session == uuid.Nil {
		return "target_unverified"
	}
	if b.Since.IsZero() || observed.Before(b.Since) || observed.After(now) || now.Sub(observed) >= MaxAge || !now.Before(b.Expires) {
		return "expired"
	}
	id := c.turn
	if source == Desktop {
		if c.item == uuid.Nil {
			return "uncorroborated"
		}
		if c.started.Before(b.Since) || c.started.After(now) || now.Sub(c.started) >= MaxAge {
			return "expired"
		}
		id = c.item
		observed = c.started
	}
	event := Event{Version: 1, Kind: "PromptSubmitted", Source: source, Session: c.session, Submission: id, SubmittedAt: observed.UTC(), TargetRef: b.TargetRef, Matching: "local_text"}
	select {
	case ready <- Local{Event: event, candidate: c, bound: b}:
		return "published"
	default:
		return "receiver_unavailable"
	}
}

// Local keeps the matcher input separate from the event's JSON representation.
type Local struct {
	Event
	candidate Candidate
	bound     Binding
}

func (v Local) TextIfCurrent(live Binding, now time.Time) string {
	if !v.Current(live, now) {
		return ""
	}
	return v.candidate.text()
}
