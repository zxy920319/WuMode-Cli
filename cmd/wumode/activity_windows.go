package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Only the observation wire type is stored. Business requests and their
// queue never pass through an activity retry.
type observation struct {
	Version    int       `json:"version"`
	ID         uuid.UUID `json:"event_id"`
	Generation int64     `json:"generation"`
	Sequence   int64     `json:"sequence"`
	ObservedAt time.Time `json:"observed_at"`
	TTL        int       `json:"ttl_seconds"`
	Kind       string    `json:"kind"`
	Turn       string    `json:"turn,omitempty"`
	Child      string    `json:"child,omitempty"`
	Call       string    `json:"call,omitempty"`
}

type activityJournal struct {
	Generation, Sequence      int64
	LastReceipt, LastObserved time.Time
	Pending                   []observation
}

// Do not hold the file lock during HTTPS. A late ACK can remove only its own event.
func (p profile) activityState(dir string, edit func(*activityJournal) error) (activityJournal, error) {
	var j activityJournal
	dir = productJoin(dir, "activity")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return j, err
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(p.Origin+"\x00"+p.Project.String()+"\x00"+p.Native+"\x00"+p.Token)))
	unlock, err := writerLock(dir, key)
	for i := 0; err == busy && i < 20; i++ {
		time.Sleep(5 * time.Millisecond)
		unlock, err = writerLock(dir, key)
	}
	if err != nil {
		return j, err
	}
	defer unlock()
	path := filepath.Join(dir, key+".dpapi")
	data, err := os.ReadFile(path)
	if err == nil {
		raw, e := protect(data, true)
		if e != nil || json.Unmarshal(raw, &j) != nil {
			return j, invalid
		}
	} else if !os.IsNotExist(err) {
		return j, err
	}
	if edit == nil {
		return j, nil
	}
	if err = edit(&j); err != nil {
		return j, err
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return j, invalid
	}
	sealed, err := protect(raw, false)
	if err != nil {
		return j, err
	}
	f, err := os.CreateTemp(dir, ".event-*")
	if err != nil {
		return j, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(sealed)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil || os.Rename(f.Name(), path) != nil {
		return j, errors.New("cannot save activity")
	}
	return j, nil
}

func (p profile) queueObservation(dir string, event observation) (activityJournal, error) {
	return p.activityState(dir, func(j *activityJournal) error {
		if len(j.Pending) >= 512 {
			return errors.New("activity queue full; run activity sync")
		}
		if event.Kind == "session_start" || j.Generation == 0 {
			j.Generation = max(j.Generation+1, time.Now().UnixMicro())
			j.Sequence = 0
		}
		j.Sequence++
		event.ID = uuid.New()
		event.Generation, event.Sequence = j.Generation, j.Sequence
		event.Version, event.TTL = 1, 60
		event.ObservedAt = time.Now().UTC()
		j.LastObserved = event.ObservedAt
		j.Pending = append(j.Pending, event)
		return nil
	})
}

func (p profile) deliverObservation(dir string, event observation, timeout time.Duration) error {
	if !validOrigin(p.Origin) || p.Token == "" || p.Project == uuid.Nil || p.Native == "" {
		return invalid
	}
	client, err := p.httpsClient()
	if err != nil {
		return err
	}
	client.Timeout = timeout
	data, err := json.Marshal(event)
	if err != nil {
		return invalid
	}
	out, err := p.callWithClient(client, "manage", remote.Request{Kind: "activity_observe", Key: event.ID, Task: data})
	if err != nil {
		return err
	}
	var ack struct {
		ID       uuid.UUID `json:"event_id"`
		Accepted bool      `json:"accepted"`
	}
	if json.Unmarshal(out.Context, &ack) != nil || ack.ID != event.ID || !ack.Accepted {
		return errors.New("unconfirmed activity receipt")
	}
	_, err = p.activityState(dir, func(j *activityJournal) error {
		j.Pending = slices.DeleteFunc(j.Pending, func(e observation) bool { return e.ID == event.ID })
		j.LastReceipt = time.Now().UTC()
		return nil
	})
	return err
}

func activityCommand(p profile, dir string, args []string, in io.Reader, out io.Writer) error {
	if len(args) != 1 {
		return invalid
	}
	switch args[0] {
	case "codex":
		var hook codexActivity
		if json.NewDecoder(in).Decode(&hook) != nil || hook.Session != p.Native || p.Token == "" {
			return invalid
		}
		event, err := hook.observation()
		if err != nil {
			return err
		}
		j, err := p.queueObservation(dir, event)
		if err != nil {
			return err
		}
		// Prioritize current activity. Bound the hook delay even after an outage.
		// An uncertain receipt remains in the journal until the next opportunity.
		if p.deliverObservation(dir, j.Pending[len(j.Pending)-1], 1100*time.Millisecond) == nil && len(j.Pending) > 1 {
			_ = p.deliverObservation(dir, j.Pending[0], 550*time.Millisecond)
		}
		_, err = fmt.Fprintln(out, "{}")
		return err
	case "status", "sync":
		j, err := p.activityState(dir, nil)
		if err != nil {
			return err
		}
		if args[0] == "sync" {
			for _, e := range j.Pending {
				if err = p.deliverObservation(dir, e, 5*time.Second); err != nil {
					return err
				}
			}
			j, err = p.activityState(dir, nil)
			if err != nil {
				return err
			}
		}
		return json.NewEncoder(out).Encode(map[string]any{"last_observed": j.LastObserved, "pending": len(j.Pending), "last_receipt": j.LastReceipt, "sequence": j.Sequence})
	default:
		return invalid
	}
}

func (h codexActivity) observation() (observation, error) {
	var e observation
	alias := func(field, value string) string {
		if value == "" {
			return ""
		}
		return uuid.NewSHA1(uuid.NameSpaceOID, []byte(h.Session+"\x00"+field+"\x00"+value)).String()
	}
	e.Turn = alias("turn", h.Turn)
	switch h.Event {
	case "SessionStart":
		e.Kind = "session_start"
	case "UserPromptSubmit":
		e.Kind = "heartbeat" // another hook may reject the prompt
	case "PreModelRequest":
		e.Kind = "turn_start"
	case "PreToolUse", "PostToolUse", "PermissionRequest":
		e.Call = alias("call", h.Tool)
		e.Kind = map[string]string{"PreToolUse": "tool_start", "PostToolUse": "tool_end", "PermissionRequest": "wait_approval"}[h.Event]
	case "SubagentStart", "SubagentStop":
		if h.Agent == "" {
			return e, invalid
		}
		e.Child = alias("child", h.Agent)
		e.Kind = "child_start"
		if h.Event == "SubagentStop" {
			e.Kind = "child_end"
		}
	case "Interrupt":
		e.Kind = "interrupt"
	case "Stop":
		e.Kind = "stop"
	case "SessionEnd":
		e.Kind = "session_end"
	default:
		return e, invalid
	}
	return e, nil
}
