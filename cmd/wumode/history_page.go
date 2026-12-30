package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func historyQuery(args []string) (remote.Request, error) {
	q := remote.Request{HistoryPage: "events"}
	f := map[string]any{"limit": 6}
	seen := map[string]bool{}
	for len(args) > 0 {
		k := args[0]
		args = args[1:]
		if seen[k] {
			return remote.Request{}, invalid
		}
		seen[k] = true
		if k == "--expand" {
			f["expand"] = true
			continue
		}
		if k == "--recent" && (len(args) == 0 || strings.HasPrefix(args[0], "--")) {
			continue
		}
		if len(args) == 0 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "--") {
			return remote.Request{}, invalid
		}
		v := args[0]
		args = args[1:]
		switch k {
		case "--recent":
			n, e := strconv.Atoi(v)
			if e != nil || n < 1 || n > 25 {
				return remote.Request{}, invalid
			}
			f["limit"] = n
		case "--ticket":
			if id, e := uuid.Parse(v); e == nil {
				if id == uuid.Nil {
					return remote.Request{}, invalid
				}
				q.Object = id
			} else if len(v) <= 64 {
				q.TicketKey = v
			} else {
				return remote.Request{}, invalid
			}
		case "--type", "--search":
			if len(v) > 256 {
				return remote.Request{}, invalid
			}
			f[k[2:]] = v
		case "--cursor":
			if len(v) > 1024 {
				return remote.Request{}, invalid
			}
			f["cursor"] = v
		case "--since":
			if _, err := time.Parse(time.RFC3339, v); err != nil {
				return remote.Request{}, invalid
			}
			f["since"] = v
		default:
			return remote.Request{}, invalid
		}
	}
	q.Task, _ = json.Marshal(f)
	return q, nil
}

func (d *dailySession) historyPage(q remote.Request) (any, error) {
	op, ok := d.live.Context.Operations["board.history_events"]
	if !ok || op.Status == "unsupported" {
		return nil, capabilityError("unsupported")
	}
	if op.Status != "available" || op.Target != "project" || op.Entry != "history events" {
		return nil, errDenied
	}
	r, err := d.send("history", q)
	if err != nil {
		return nil, err
	}
	var p struct {
		Project uuid.UUID
		Events  []json.RawMessage
	}
	var f struct{ Limit int }
	if json.Unmarshal(q.Task, &f) != nil || json.Unmarshal(r.Context, &p) != nil || p.Project != d.live.Context.Project || p.Events == nil || len(p.Events) > f.Limit {
		return nil, capabilityError("target_mismatch")
	}
	return r, nil
}
