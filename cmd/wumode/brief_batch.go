package main

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"io"
	"regexp"
	"strings"
)

var briefNumber = regexp.MustCompile("^[0-9]{1,12}$")

func batchBrief(id uuid.UUID, route projectAccess, call packCall, args []string, out io.Writer) error {
	who, err := checkReader(id, route, call)
	if err != nil {
		return err
	}
	info, err := briefOverview(id, call)
	if err != nil {
		return err
	}
	keys, err := ticketNumbers(info, args)
	if err != nil {
		return err
	}
	items, partial := briefItems(packReader{identity: who, call: call}, id, keys)
	after, err := checkReader(id, route, call)
	if err != nil {
		return err
	}
	if after != who {
		return errDenied
	}
	result := summaryFields{"project": info.Name, "device_scopes": summaryFields{"read": true, "claim": who.Claim, "execution:start": who.Start}, "tickets": items, "partial": partial}
	if err = json.NewEncoder(out).Encode(result); err != nil {
		return err
	}
	if partial {
		return packExit(7)
	}
	return nil
}

func briefItems(reader TicketReader, id uuid.UUID, keys []string) ([]summaryFields, bool) {
	items := make([]summaryFields, 0, len(keys))
	partial := false
	for _, key := range keys {
		item := summaryFields{"key": key}
		items = append(items, item)
		r, e := reader.Ticket(key, uuid.Nil)
		var v packView
		if e != nil || r.Ticket == nil || r.TicketKey != key || json.Unmarshal(r.Context, &v) != nil || v.Ticket.Project != id || v.Ticket.ID != *r.Ticket {
			partial = true
			item["error"] = "Ticket unavailable. Check project, number and read access."
			if e == coreHTTPError(403) || e == errDenied {
				item["error"] = "Read denied. Check authorization."
			}
			if e != nil && connectionFailed(e) {
				item["error"] = "Connection failed. Check Hub availability."
			}
			continue
		}
		t := v.Ticket
		d := t.Definition
		item["state"] = r.State
		item["version"] = t.Version
		if projectBriefDefinition(item, t.Title, d) {
			partial = true
		}
		if t.Parent != uuid.Nil {
			item["parent"] = t.Parent
		}
		if len(d.Dependencies) > 0 {
			item["dependencies"] = d.Dependencies
		}
		if len(d.Specs) > 0 {
			item["specs"] = d.Specs
		}
	}
	return items, partial
}

// Batch and implementation reads share the same complete, sanitized ticket text.
func projectBriefDefinition(item summaryFields, title string, d packDefinition) (redacted bool) {
	clean := func(s string) string {
		safe := safePackLinks(privateLine.ReplaceAllString(s, "[redacted]"))
		if safe != s {
			item["redacted"] = true
			redacted = true
		}
		return safe
	}
	item["title"] = clean(title)
	item["goal"] = clean(d.Goal)
	item["description"] = clean(d.Description)
	for _, list := range [][]string{d.Scope, d.Exclusions} {
		for i, s := range list {
			list[i] = clean(s)
		}
	}
	item["scope"] = d.Scope
	item["out_of_scope"] = d.Exclusions
	for i, a := range d.Acceptance {
		d.Acceptance[i].Text = clean(a.Text)
	}
	item["acceptance"] = d.Acceptance
	return redacted
}

func ticketNumbers(info briefProject, args []string) ([]string, error) {
	keys := make([]string, len(args))
	for i, a := range args {
		n := strings.TrimPrefix(a, info.ProjectKey+"-")
		if !briefNumber.MatchString(n) || strings.Trim(n, "0") == "" {
			return nil, fmt.Errorf("use a ticket number or %s-N", info.ProjectKey)
		}
		for len(n) < 3 {
			n = "0" + n
		}
		keys[i] = info.ProjectKey + "-" + n
	}
	return keys, nil
}
