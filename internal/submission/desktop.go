package submission

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// Corroborate accepts a single live app-server notification from the owning
// host. The caller must attest the connection and that the input was manual.
// No thread/read history, secondary server or user-supplied JSON can do this.
// 'startedAtMs' is native wall time, so clock skew causes a safe drop.
func (c Candidate) Corroborate(in io.Reader) (Candidate, string) {
	const limit = 2 << 20
	var n struct {
		Method string
		Params struct {
			ThreadID, TurnID string
			StartedAtMs      int64
			Item             struct {
				Type, ID string
				Content  []struct{ Type, Text string }
			}
		}
	}
	b, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(b) > limit || !utf8.Valid(b) || json.Unmarshal(b, &n) != nil {
		return Candidate{}, "invalid_event"
	}
	p := n.Params
	if n.Method != "item/started" || p.Item.Type != "userMessage" || len(p.Item.Content) != 1 || p.Item.Content[0].Type != "text" {
		return Candidate{}, "not_user_submit"
	}
	if c.text == nil || p.ThreadID != c.session.String() || p.TurnID != c.turn.String() || p.StartedAtMs <= 0 || strings.TrimSpace(p.Item.ID) == "" || len(p.Item.ID) > 512 || p.Item.Content[0].Text != c.text() {
		return Candidate{}, "uncorroborated"
	}
	return c.withItem(p.Item.ID, time.UnixMilli(p.StartedAtMs)), ""
}

func (c Candidate) withItem(id string, at time.Time) Candidate {
	// A steer can share a turn. Scope the opaque native item ID to that turn.
	// No text, timestamp or UI-supplied clientId participates in identity.
	digest := sha256.Sum256([]byte("codex/item/v1\x00" + c.session.String() + "\x00" + c.turn.String() + "\x00" + id))
	copy(c.item[:], digest[:16])
	c.item[6] = c.item[6]&0x0f | 0x80 // RFC 9562 custom UUID
	c.item[8] = c.item[8]&0x3f | 0x80
	c.started = at
	return c
}

// Current checks the trusted host's fresh observation again at consumption.
// TargetRef must rotate even on A -> B -> A within the same native window.
func (v Local) Current(live Binding, now time.Time) bool {
	return v.candidate.text != nil && live == v.bound && v.Session == v.candidate.session && v.Source == live.Source &&
		v.Session == live.Session && v.TargetRef != "" && v.TargetRef == live.TargetRef &&
		!v.SubmittedAt.Before(live.Since) && !now.Before(v.SubmittedAt) && now.Sub(v.SubmittedAt) < MaxAge && now.Before(live.Expires)
}

// Binding returns the immutable target established during native verification.
func (v Local) Binding() Binding { return v.bound }
