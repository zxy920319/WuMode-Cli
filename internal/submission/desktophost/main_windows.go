// Package desktophost implements a user-scoped opt-in Windows adapter.
package desktophost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/submission"
	"golang.org/x/sys/windows"
)

type observation struct {
	Witness       submission.Witness
	Session, Turn uuid.UUID
	Fixture       int
	FinalLF, CRLF bool
	Reason        string
	WindowField   bool
	ThreadEnv     bool
	Window        submission.Window
	Chain         bool
	Foreground    bool
}

func inspect(r io.Reader) (observation, bool) {
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	var v struct {
		Event   string          `json:"hook_event_name"`
		Session string          `json:"session_id"`
		Turn    string          `json:"turn_id"`
		Prompt  string          `json:"prompt"`
		Window  json.RawMessage `json:"window_id"`
		HWND    json.RawMessage `json:"hwnd"`
		Client  json.RawMessage `json:"client_id"`
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &v) != nil || v.Event != "UserPromptSubmit" {
		return observation{}, false
	}
	var fixture int
	// Codex Desktop can include a terminal newline in a submitted text
	// item. Normalize the lab discriminator only, never the matcher input.
	fixtureText := strings.ReplaceAll(v.Prompt, "\r\n", "\n")
	switch strings.TrimSuffix(fixtureText, "\n") {
	case "WAZA43-A":
		fixture = 1
	case "WAZA43-B":
		fixture = 2
	case "WAZA43-A\nWAZA43-B":
		fixture = 3
	default:
		return observation{}, false
	}
	_, reason := submission.ReadCodex(bytes.NewReader(raw))
	s, _ := uuid.Parse(v.Session)
	t, _ := uuid.Parse(v.Turn)
	return observation{Session: s, Turn: t, Fixture: fixture, FinalLF: strings.HasSuffix(fixtureText, "\n"), CRLF: strings.Contains(v.Prompt, "\r\n"), Reason: reason,
		WindowField: len(v.Window)+len(v.HWND)+len(v.Client) > 0,
		ThreadEnv:   s != uuid.Nil && os.Getenv("CODEX_THREAD_ID") == s.String()}, true
}

func Run(args []string) {
	if len(args) != 2 {
		return
	}
	id, err := uuid.Parse(args[1])
	if err != nil || id == uuid.Nil {
		return
	}
	production := args[0] == "hook" || args[0] == "host"
	name := windows.StringToUTF16Ptr(`\\.\pipe\waza-desktopcheck-` + id.String())
	if production {
		name = windows.StringToUTF16Ptr(`\\.\pipe\wumode-desktop-` + id.String())
	}
	switch args[0] {
	case "sample", "hook":
		// Check for a live local receiver before even parsing stdin.
		h, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
		if err != nil {
			return
		}
		defer windows.CloseHandle(h)
		var pid uint32
		if windows.GetNamedPipeServerProcessId(h, &pid) != nil || !sameImage(pid) {
			return
		}
		var o observation
		var ok bool
		if production {
			c, reason := submission.ReadCodex(os.Stdin)
			if reason != "" {
				return
			}
			w := c.Witness()
			o = observation{Witness: w, Session: w.Session, Turn: w.Turn}
			ok = true
		} else {
			o, ok = inspect(os.Stdin)
		}
		if ok {
			o.Window = foreground(nil)
			o.Chain, o.Foreground = ancestry()
			if production && (!o.Chain || !o.Foreground || o.Window.Handle == 0 || o.Window != foreground(nil)) {
				return
			}
			b, _ := json.Marshal(o)
			var n uint32
			_ = windows.WriteFile(h, b, &n, nil)
		}
	case "panel", "host":
		if production && !deckPipes() {
			return
		}
		deck = production
		if !production {
			time.AfterFunc(15*time.Minute, func() { os.Exit(0) })
		}
		if !experiment(name, production) {
			os.Exit(1)
		}
	case "listen":
		time.AfterFunc(15*time.Minute, func() { os.Exit(0) })
		if !listen(name, nil, false) {
			os.Exit(1)
		}
	}
}

type ledger struct {
	sessions map[uuid.UUID]int
	seen     map[[2]uuid.UUID]bool
}

func (l *ledger) summarize(o observation) string {
	if o.Reason != "" || o.Session == uuid.Nil || o.Turn == uuid.Nil {
		return "invalid_native_candidate published=false"
	}
	if l.sessions == nil {
		l.sessions = map[uuid.UUID]int{}
		l.seen = map[[2]uuid.UUID]bool{}
	}
	if l.sessions[o.Session] == 0 {
		l.sessions[o.Session] = len(l.sessions) + 1
	}
	key := [2]uuid.UUID{o.Session, o.Turn}
	repeat := l.seen[key]
	l.seen[key] = true
	return fmt.Sprintf("fixture=%d session=%d repeated_turn=%t desktop_chain=%t foreground_owner=%t window_or_client_field=%t thread_env_matches=%t published=false", o.Fixture, l.sessions[o.Session], repeat, o.Chain, o.Foreground, o.WindowField, o.ThreadEnv)
}

func listen(name *uint16, handle func(observation), production bool) bool {
	h, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_TYPE_MESSAGE|windows.PIPE_READMODE_MESSAGE|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 0, 1024, 0, nil)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	if !production {
		fmt.Println("ready: synthetic fixtures only, 15 minutes or 12 connections")
	}
	if production {
		emit(map[string]string{"type": "ready"})
	}
	var l ledger
	for i := 0; production || i < 12; i++ {
		err := windows.ConnectNamedPipe(h, nil)
		if err != nil && err != windows.ERROR_PIPE_CONNECTED {
			return false
		}
		var pid, n uint32
		var b [1024]byte
		var o observation
		if windows.GetNamedPipeClientProcessId(h, &pid) == nil && sameImage(pid) && windows.ReadFile(h, b[:], &n, nil) == nil && json.Unmarshal(b[:n], &o) == nil {
			if !production {
				fmt.Println(l.summarize(o))
			}
			if handle != nil {
				handle(o)
			}
		}
		_ = windows.DisconnectNamedPipe(h)
	}
	return true
}
