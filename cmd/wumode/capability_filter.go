package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type capabilitySelection struct {
	capabilityResult
	Aliases map[string]string `json:"aliases,omitempty"`
	NonCLI  map[string]string `json:"non_cli,omitempty"`
	Unknown []string          `json:"unknown,omitempty"`
}

func selectCapabilities(all capabilityResult, names []string) capabilitySelection {
	s := capabilitySelection{capabilityResult: all, Aliases: map[string]string{}, NonCLI: map[string]string{}}
	s.Context.Operations = map[string]capabilityOperation{}
	for _, name := range names {
		key := name
		if _, ok := all.Context.Operations[key]; !ok {
			switch name {
			case "overview", "history", "context", "claim", "start", "report", "complete", "resume", "context-facts", "resume-check":
				key = "board." + name
			case "ticket.create", "ticket.update":
				key = "board.task"
			case "assistant.dispatch":
				key = "assistant.develop"
			default:
				key = strings.TrimPrefix(name, "business:")
			}
		}
		op, ok := all.Context.Operations[key]
		if !ok {
			s.Unknown = append(s.Unknown, name)
			continue
		}
		if name != key {
			s.Aliases[name] = key
		}
		s.Context.Operations[key] = op
		switch {
		case op.Reason == "device_lease" || strings.HasPrefix(op.Entry, "assistant/v1/") || key == "assistant.take" || key == "assistant.result":
			s.NonCLI[key] = "device_lease"
		case op.Entry == "context-facts" || op.Entry == "resume-check" || key == "board.context-facts" || key == "board.resume-check":
			s.NonCLI[key] = "internal"
		}
	}
	return s
}

func filterCapabilities(args, opts []string, dir, native string, in io.Reader, out io.Writer) error {
	if len(opts) != 2 || opts[0] != "--for" {
		return fmt.Errorf("usage: capabilities --for OP[,OP...]")
	}
	names := strings.Split(opts[1], ",")
	for _, name := range names {
		if name == "" || strings.ContainsAny(name, " \t\r\n") || strings.HasPrefix(name, "-") {
			return invalid
		}
	}
	// Preserve the full read's route, version and identity checks, including on failure.
	var b bytes.Buffer
	if err := boundCommand(args[:len(args)-len(opts)], dir, native, in, &b); err != nil {
		if _, e := b.WriteTo(out); e != nil {
			return e
		}
		return err
	}
	var all capabilityResult
	if json.Unmarshal(b.Bytes(), &all) != nil || all.Context.Protocol != 1 {
		return capabilityFailure(out, "invalid_response")
	}
	return json.NewEncoder(out).Encode(selectCapabilities(all, names))
}
