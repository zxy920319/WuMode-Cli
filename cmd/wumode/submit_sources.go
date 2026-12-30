package main

import (
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

// Keep the legacy Codex capability response stable. This index covers the
// complete hook catalog plus native session resolvers outside that catalog.
// Versions describe observations, never a guess about the running installation.
type submitSource struct {
	Source      string `json:"source"`
	Integration string `json:"integration"`
	Observed    string `json:"observed_version"`
	Identity    string `json:"identity"`
	Signal      string `json:"signal"`
	Evidence    string `json:"evidence"`
	Reason      string `json:"reason"`
	Mode        string `json:"mode"`
	CanInspect  bool   `json:"inspect"`
}

func submitSources(out io.Writer) error {
	c, err := loadHookCatalog()
	if err != nil {
		return err
	}
	var rows []submitSource
	add := func(id, kind, ver, identity, signal, proof, reason string, inspect bool) {
		rows = append(rows, submitSource{id, kind, ver, identity, signal, proof, reason, "copy_only", inspect})
	}
	for _, h := range c.Harnesses {
		switch h.ID {
		case "codex":
			reason := "no_active_panel"
			if nativeSubmit == nil {
				reason = "platform_unsupported"
			}
			add("codex-desktop", "opt_in", "26.1218.14179.0 / 0.180.0-alpha.5.1", "session_id+turn_id+item.id+visible_activation", "UserPromptSubmit", "desktop_verified", reason, true)
			add("codex-cli", "identity", "0.175.0", "CODEX_THREAD_ID+turn_id", "UserPromptSubmit", "candidate_only", "terminal_binding_unverified", true)
		case "cursor":
			add(h.ID, h.AdapterStatus, "3.36.4", "conversation_id+generation_id", "beforeSubmitPrompt", "contract_only", "cancellable_before_submit", true)
		case "dsh":
			for _, v := range []struct{ id, ver string }{{"dsh-cli", "0.4.0-rc.1"}, {"dsh-desktop", "0.4.0.0"}} {
				add(v.id, h.AdapterStatus, v.ver, "agent.id / DSH_SESSION_ID", "agent/created", "session_only", "no_verified_submit_or_target", true)
			}
		case "antigravity":
			add("antigravity-cli", h.AdapterStatus, "1.6.4", "ANTIGRAVITY_CONVERSATION_ID", "unverified", "identity_only", "no_verified_submit_or_target", false)
		default:
			add(h.ID, h.AdapterStatus, "unverified", "unverified", "unverified", "unverified", "catalog_only", false)
		}
	}
	add("codebuddy-cli", "identity", "2.191.9", "session_id+generation_id", "UserPromptSubmit", "contract_only", "cancellable_before_submit", true)
	return json.NewEncoder(out).Encode(map[string]any{"version": 1, "event": "PromptSubmitted", "scope": "standalone", "sources": rows})
}

// Inspect one bounded native input. Keep these probes off the actual hook
// return channels. In particular diagnostics must never be model context.
func inspectSource(id string, in io.Reader, out io.Writer) error {
	if id == "codex-cli" || id == "codex-desktop" {
		return promptSubmitCommand([]string{"inspect"}, in, out)
	}
	if id != "cursor" && id != "codebuddy-cli" && id != "dsh-cli" && id != "dsh-desktop" {
		return invalid
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	var v struct {
		Name         string `json:"hook_event_name"`
		Conversation string `json:"conversation_id"`
		Session      string `json:"session_id"`
		Generation   string `json:"generation_id"`
		Prompt       string `json:"prompt"`
		Agent        struct {
			ID string `json:"id"`
		} `json:"agent"`
		Event     string `json:"event"`
		Cancelled bool   `json:"cancelled"`
	}
	reason := "invalid_event"
	identity := false
	valid := false
	if err == nil && len(raw) <= limit && utf8.Valid(raw) && json.Unmarshal(raw, &v) == nil {
		switch {
		case v.Cancelled:
			reason = "cancelled"
		case strings.HasPrefix(id, "dsh-"):
			if v.Event == "agent/created" {
				_, identity = safeHookSession(v.Agent.ID)
				reason = "not_user_submit"
				if !identity {
					reason = "missing_identity"
				}
			}
		default:
			want, session := "beforeSubmitPrompt", v.Conversation
			if id == "codebuddy-cli" {
				want, session = "UserPromptSubmit", v.Session
			}
			_, hasSession := safeHookSession(session)
			_, generation := safeHookSession(v.Generation)
			identity = hasSession && generation
			switch {
			case v.Name != want:
				reason = "not_user_submit"
			case !identity:
				reason = "missing_identity"
			case strings.TrimSpace(v.Prompt) == "":
				reason = "missing_text"
			default:
				valid = true
				reason = "cancellable_before_submit"
			}
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"source": id, "identified": identity, "valid_candidate": valid, "published": false, "mode": "copy_only", "reason": reason})
}
