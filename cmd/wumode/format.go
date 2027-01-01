package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// Parse before dispatch: an unsupported display option must never start a write.
func formattedRun(args []string, dir, native string, in io.Reader, out io.Writer) error {
	if len(args) < 2 || args[1] == "--format" {
		return fmt.Errorf("usage: wumode --format json|compact|human|debug [flags] COMMAND")
	}
	mode, args := args[0], args[1:]
	if mode == "json" {
		return run(args, dir, native, in, out)
	}
	if mode != "compact" && mode != "human" && mode != "debug" {
		return fmt.Errorf("unknown format; choose json, compact, human or debug")
	}
	_, rest, err := takeSessionFlag(args)
	if err != nil {
		return err
	}
	a := packArgs(rest)
	if len(a) == 0 {
		return invalid
	}
	switch a[0] {
	case "status", "overview", "next", "capabilities", "context", "compile-context", "calendar", "inbox", "brief":
	default:
		return fmt.Errorf("unsupported view. Run wumode --help for supported reads")
	}
	if mode == "compact" && a[0] == "brief" {
		if _, intent, err := briefOptions(a); err == nil && intent == "resume" {
			return run(args, dir, native, in, compactResumeWriter{out})
		}
	}
	if mode == "compact" && a[0] == "compile-context" {
		return run(args, dir, native, in, compactPackWriter{out})
	}
	page := 1
	if mode == "compact" && a[0] == "calendar" && len(args) > 2 && args[len(args)-2] == "--page" {
		page, err = strconv.Atoi(args[len(args)-1])
		if err != nil || page < 1 {
			return invalid
		}
		args = args[:len(args)-2]
	}
	var buf bytes.Buffer
	err = run(args, dir, native, in, &buf)
	if err == nil && mode == "compact" && a[0] == "calendar" {
		return agendaPage(buf.Bytes(), page, out)
	}
	return renderView(mode, a[0], buf.Bytes(), err, out)
}

func renderView(mode, cmd string, raw []byte, runErr error, out io.Writer) error {
	if mode == "debug" {
		// Never forward payloads, identifiers, dynamic errors or untrusted strings.
		code := 0
		if runErr != nil {
			code = 1
			var e packExit
			if errors.As(runErr, &e) {
				code = int(e)
			} else {
				runErr = errors.New("read failed; use json for details")
			}
		}
		if err := json.NewEncoder(out).Encode(map[string]any{"command": cmd, "bytes": len(raw), "exit": code}); err != nil {
			return err
		}
		return runErr
	}
	if runErr != nil || len(raw) == 0 {
		if _, err := out.Write(raw); err != nil {
			return err
		}
		return runErr
	}
	if mode == "human" {
		var b bytes.Buffer
		if err := json.Indent(&b, raw, "", "  "); err != nil {
			return invalid
		}
		_, err := b.WriteTo(out)
		return err
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return invalid
	}
	switch cmd {
	case "brief":
		if obj["tickets"] != nil {
			_, err := out.Write(raw)
			return err
		}
		return compactBrief(raw, out)
	case "overview":
		// Keep current guidance, requirements and unknown fields. History is opt-in.
		var ctx map[string]json.RawMessage
		if json.Unmarshal(obj["context"], &ctx) != nil {
			return invalid
		}
		omitted := []string{}
		for _, field := range []string{"Recent", "TicketKeys"} {
			if _, ok := ctx[field]; ok {
				delete(ctx, field)
				omitted = append(omitted, field)
			}
		}
		if len(omitted) > 0 {
			obj["context"], _ = json.Marshal(ctx)
			obj["projection"], _ = json.Marshal(map[string]any{"omitted": omitted, "expand": "--format json overview"})
		}
	case "next":
		if obj["candidates"] != nil {
			return writeCompactSuggestion(raw, out)
		}
		var tickets []json.RawMessage
		if json.Unmarshal(obj["tickets"], &tickets) != nil {
			return invalid
		}
		if len(tickets) > 5 {
			obj["tickets"], _ = json.Marshal(tickets[:5])
			obj["projection"], _ = json.Marshal(map[string]any{"omitted": len(tickets) - 5, "expand": "--format json next"})
		}
	}
	return json.NewEncoder(out).Encode(obj)
}
