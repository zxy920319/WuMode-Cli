package submission

import (
	"crypto/sha256"
	"encoding/json"
	"github.com/google/uuid"
	"io"
	"time"
)

// Witness is transient and local. The hook passes only this metadata to the
// host. The nonce keeps fingerprints unlinkable across distinct receipts.
// The digest is a correlation check, never an identity or authorization.
type Witness struct {
	Session, Turn, Nonce uuid.UUID
	Digest               [32]byte
}

func (c Candidate) Witness() Witness {
	if c.text == nil {
		return Witness{}
	}
	w := Witness{Session: c.session, Turn: c.turn, Nonce: uuid.New()}
	w.Digest = w.digest(c.text())
	return w
}
func (w Witness) digest(s string) [32]byte {
	return sha256.Sum256(append(w.Nonce[:16:16], s...))
}
func (w Witness) CheckTurn(in io.Reader, observed, now time.Time) (Candidate, string) {
	if w.Session == uuid.Nil || w.Turn == uuid.Nil || w.Nonce == uuid.Nil {
		return Candidate{}, "invalid_event"
	}
	return Candidate{session: w.Session, turn: w.Turn}.checkTurn(in, observed, now, func(s string) bool { return w.digest(s) == w.Digest })
}

// CheckTurn is only a corroborator for a live hook from the same verified
// source. The host must query that exact thread/turn, newest first. It must
// never poll history for submissions. The lookup cannot create a Candidate.
func (c Candidate) CheckTurn(in io.Reader, observed, now time.Time) (Candidate, string) {
	if c.text == nil {
		return Candidate{}, "invalid_event"
	}
	return c.checkTurn(in, observed, now, func(s string) bool { return s == c.text() })
}

func (c Candidate) checkTurn(in io.Reader, observed, now time.Time, matches func(string) bool) (Candidate, string) {
	if observed.After(now) || now.Sub(observed) >= MaxAge {
		return Candidate{}, "expired"
	}
	var reply struct {
		Data []struct {
			TurnID      string
			StartedAtMs int64
			Item        struct {
				Type, ID, ClientID string
				Content            []struct{ Type, Text string }
			}
		}
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &reply) != nil {
		return Candidate{}, "invalid_event"
	}
	var found Candidate
	for _, entry := range reply.Data {
		m := entry.Item
		if m.Type != "userMessage" {
			continue
		}
		start := time.UnixMilli(entry.StartedAtMs)
		if start.After(now) || start.After(observed.Add(500*time.Millisecond)) || observed.Sub(start) > time.Second || now.Sub(start) >= MaxAge {
			continue
		}
		if entry.TurnID != c.turn.String() || m.ClientID == "" || m.ID == "" || len(m.ID) > 512 || len(m.Content) != 1 || m.Content[0].Type != "text" {
			return Candidate{}, "uncorroborated"
		}
		text := m.Content[0].Text
		if text == "" || !matches(text) {
			continue
		}
		if found.text != nil {
			return Candidate{}, "ambiguous"
		}
		found = c.withItem(m.ID, start)
		found.text = func() string { return text }
	}
	if found.text == nil {
		return Candidate{}, "item_unavailable"
	}
	return found, ""
}
