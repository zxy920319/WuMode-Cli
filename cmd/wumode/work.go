package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// A review binds the next start to the exact route and ticket just seen.
// It conveys no authority. The ordinary lifecycle still verifies ownership.
func reviewStamp(v remote.Response) string {
	raw, _ := json.Marshal([]any{v.Device, v.Session, v.Ticket, v.TicketKey, v.Snapshot, v.Version, v.State, v.Execution, v.Assigned, v.ContextChanged, v.LatestProgress})
	h := sha256.Sum256(raw)
	return fmt.Sprintf("%x", h[:12])
}

func workBlocker(who readerIdentity, v ticketView) string {
	switch {
	case v.State == "done":
		return "Already done."
	case v.State == "backlog":
		if v.Requirements.Leaf != nil && !*v.Requirements.Leaf {
			return "Backlog group. Select an executable leaf."
		}
		if !v.Requirements.Ticket.Prepared {
			return "Backlog. Review and prepare the plan before scheduling."
		}
		if !who.Plan {
			return "Backlog. Leave scheduling to an authorized planner."
		}
		return "Backlog. Check scheduling and ownership before moving to todo."
	case v.State == "blocked":
		return "Blocked. Resolve the blocker before resuming."
	case v.Continuable != nil:
		return "Another session owns this execution. Check handoff before taking over."
	case v.Requirements.Leaf == nil || !*v.Requirements.Leaf:
		return "Select an executable leaf."
	case !v.Requirements.Ticket.Prepared:
		return "Review and prepare the ticket plan."
	case v.State == "in_progress":
		if v.Assigned && v.Execution != nil && *v.Execution != uuid.Nil {
			return ""
		}
		return "Execution belongs to another session or is missing."
	case v.State != "todo" || !v.Requirements.Ready:
		return "Check readiness and unfinished dependencies."
	case !who.Start || !v.Assigned && !who.Claim:
		return "Missing claim or execution:start access."
	}
	return ""
}

// A numeric lookup needs the project key. Pin the overview to the same
// device/session as every subsequent read, including explicit UUID routes.
func numberRoute(argv []string, dir, native, name string) (packCall, projectAccess, profile, error) {
	if len(packArgs(argv)) == len(argv) {
		call, route, err := briefRoute(dir, native, name)
		if err != nil {
			return nil, route, profile{}, err
		}
		p, err := profileFor(native, route)
		return call, route, p, err
	}
	p, route, err := packProfile(argv, dir, native)
	if err != nil {
		return nil, route, p, err
	}
	r, err := p.call("overview", remote.Request{})
	if err != nil {
		return nil, route, p, err
	}
	if r.Device == uuid.Nil || route.Explicit && route.Device != r.Device {
		return nil, route, p, errDenied
	}
	route.Device, route.Origin = r.Device, p.Origin
	call, err := checkedBriefCall(checkoutFile{}, route, &r, p.call)
	return call, route, p, err
}

func workCommand(argv []string, dir, native string, out io.Writer) error {
	args := packArgs(argv)[1:]
	name := ""
	if len(args) >= 2 && args[0] == "--project" {
		name, args = args[1], args[2:]
		if argv[0] != "work" || !validSlug(name) {
			return invalid
		}
	}
	var reuse pack.WorkReuse
	if len(args) > 0 && args[0] == "--full" {
		reuse.Full = true
		args = args[1:]
	}
	if len(args) >= 2 && args[0] == "--present" {
		reuse.Present, args = args[1], args[2:]
		if _, err := hex.DecodeString(reuse.Present); reuse.Full || err != nil || len(reuse.Present) != 32 {
			return invalid
		}
	}
	if len(args) < 1 || len(args) > 16 {
		return invalid
	}
	call, route, p, err := numberRoute(argv, dir, native, name)
	if err != nil {
		return err
	}
	info, err := briefOverview(route.Project, call)
	if err != nil {
		return err
	}
	keys, err := ticketNumbers(info, args)
	if err != nil {
		return err
	}
	return reviewWork(keys, route, reuse, call, p.openPackMemory(dir, route, time.Now().Add(15*time.Second)), out)
}

func reviewWork(keys []string, route projectAccess, reuse pack.WorkReuse, call packCall, mem memoryOpener, out io.Writer) error {
	data, _ := json.Marshal(summaryFields{"ticket_keys": keys, "purpose": "work"})
	req, err := parsePackRequest(bytes.NewReader(data))
	if err != nil {
		return err
	}
	project := route.Project
	who, err := checkReader(project, route, call)
	if err != nil {
		return err
	}
	reader := packReader{identity: who, call: call}
	var accepted []string
	var results []pack.Result
	var blocked []summaryFields
	next := map[string]string{}
	checkouts := map[string]string{}
	reuse.Scope = bindingDigest(route.Origin, who)
	failed := false
	for _, key := range keys {
		r, e := reader.Ticket(key, uuid.Nil)
		var v packView
		view := ticketView{Response: r}
		item := summaryFields{"key": key}
		if e != nil || r.TicketKey != key || json.Unmarshal(r.Context, &v) != nil || v.Ticket.Project != project || v.Ticket.ID != *r.Ticket || json.Unmarshal(r.Context, &view.Requirements) != nil {
			if e == coreHTTPError(403) || e == errDenied {
				return errDenied
			}
			item["error"] = "Ticket unavailable. Check project, number and read access."
			failed = true
			blocked = append(blocked, item)
			continue
		}
		if reason := workBlocker(who, view); reason != "" {
			item["blocker"] = reason
			item["state"] = r.State
			if projectBriefDefinition(item, v.Ticket.Title, v.Ticket.Definition) {
				failed = true
			} else if who.Plan && !v.CharterChanged && schedulable(view) {
				item["schedule_if_authorized"] = routePrefix(route) + " ticket schedule " + key + " --if-current " + reviewStamp(r)
			}
			blocked = append(blocked, item)
			continue
		}

		// Reuse the preflight as the first sample. The compiler independently
		// verifies a fresh snapshot after reading every required source.
		first := true
		read := func(action string, q remote.Request) (remote.Response, error) {
			if action == "context" && first && q.TicketKey == key {
				first = false
				return r, nil
			}
			return call(action, q)
		}
		current := req
		current.reviewCharter = v.CharterChanged
		current.Key, current.Keys = key, nil
		result, e := readPackWith(current, project, route, read, func(id readerIdentity, _ pack.Input, result pack.Result) (pack.Result, error) {
			if id != who {
				return pack.Result{}, errDenied
			}
			if result.Basis.RowVersion != r.Version || result.Basis.SnapshotID != r.Snapshot.String() || result.Basis.State != r.State {
				return pack.Result{}, pack.Fail("source_changed")
			}
			return result, nil
		}, mem)
		if e != nil || result.Status != "complete" {
			if e == coreHTTPError(403) || e == errDenied {
				return errDenied
			}
			item["error"] = "Required context incomplete."
			item["next"] = "review_sources"
			if e != nil {
				problem := packFailure(e)
				item["error"], item["next"] = problem.Code, problem.Action
			}
			failed = true
			blocked = append(blocked, item)
			continue
		}
		accepted = append(accepted, key)
		results = append(results, result)
		// A handoff or a new execution invalidates a prior review even when
		// the published rules themselves have not changed.
		reuse.Scope += reviewStamp(r) + ":" + result.Advice + ";"
		if v.CharterChanged {
			reuse.Scope += "charter-review;"
			continue
		}
		if result.Advice != "review" {
			// A verified stop or reconciliation instruction is already in
			// the view. Never offer a competing start action.
			continue
		}
		if !r.ContextChanged {
			// Preflight only actionable code tickets. Omit healthy diagnostics,
			// paths and the working tree contents. Start always rechecks.
			if view.Requirements.Ticket.Type == "code" && r.State == "todo" {
				if _, err := inspectWorkspace(call, view, false); err != nil {
					checkouts[key] = checkoutHint
					if errors.Is(err, errCheckout) {
						checkouts[key] = err.Error()
					}
				}
			}
			next[key] = reviewedStart(route, key, r)
		} else {
			next[key] = "Review changed requirements before acknowledging."
		}
	}
	after, err := checkReader(project, route, call)
	if err != nil {
		return err
	}
	if after != who {
		return errDenied
	}
	response := summaryFields{}
	if len(blocked) > 0 {
		response["stopped"] = blocked
	}
	if len(accepted) > 0 {
		work, err := pack.RenderWork(accepted, results, req.Budget, reuse)
		if err != nil {
			return err
		}
		response["review"] = work
		if len(checkouts) > 0 {
			response["checkout_before_start"] = checkouts
		}
		if len(next) != 0 {
			response["after_review_if_allowed"] = next
		}
	}
	if err := json.NewEncoder(out).Encode(response); err != nil {
		return err
	}
	if failed {
		return packExit(7)
	}
	return nil
}

// The default device uses the project slot. --device selects a different
// credential directory and is valid only for explicitly indexed routes.
func routePrefix(route projectAccess) string {
	prefix := "wumode"
	if route.Explicit {
		prefix += " --device " + route.Device.String()
	}
	return prefix + " --project " + route.Project.String()
}
func reviewedStart(route projectAccess, key string, r remote.Response) string {
	return routePrefix(route) + " start " + key + " --review " + reviewStamp(r)
}

func safeBranch(s string) string {
	if len(s) > 160 || privateLine.MatchString(s) || safePackLinks(s) != s {
		return "[redacted]"
	}
	return s
}
