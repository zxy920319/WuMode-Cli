package main

import (
	"encoding/json"
	"io"

	"github.com/zxy920319/WuMode-Cli/internal/submission"
)

var nativeSubmit func([]string)

// No user-provided argument can assert a binding.
func promptSubmitCommand(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 2 && (args[0] == "host" || args[0] == "hook") && nativeSubmit != nil {
		nativeSubmit(args)
		return nil
	}
	if len(args) == 2 && args[0] == "inspect" {
		return inspectSource(args[1], in, out)
	}
	if len(args) != 1 {
		return invalid
	}
	switch args[0] {
	case "sources":
		return submitSources(out)
	case "capabilities":
		return json.NewEncoder(out).Encode(map[string]any{
			"version": 1, "event": "PromptSubmitted", "sources": []map[string]any{
				{"source": submission.Desktop, "signal": "UserPromptSubmit", "supported": false, "reason": "deck_receiver_required", "opt_in": nativeSubmit != nil, "binding": "native_turn_v1", "requires": "live_hook+native_item+foreground_owner", "mode": "copy_only"},
				{"source": submission.CLI, "signal": "UserPromptSubmit", "supported": false, "reason": "terminal_binding_unverified", "mode": "copy_only"},
			},
		})
	case "inspect":
		_, reason := submission.ReadCodex(in)
		valid := reason == ""
		if valid {
			reason = "target_unverified"
		}
		return json.NewEncoder(out).Encode(map[string]any{"valid_candidate": valid, "published": false, "reason": reason})
	default:
		return invalid
	}
}
