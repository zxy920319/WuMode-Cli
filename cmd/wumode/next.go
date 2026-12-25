package main

import (
	"encoding/json"
	"io"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

const nextTicketLimit = 20

type nextTicket struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	Title     string `json:"title"`
	State     string `json:"state"`
	Version   int64  `json:"row_version"`
	ParentKey string `json:"parent_key,omitempty"`
}

type nextResult struct {
	ProjectID string       `json:"project_id"`
	Tickets   []nextTicket `json:"tickets"`
	Total     int          `json:"total"`
	Next      string       `json:"next"`
}

func summarizeNext(project uuid.UUID, raw json.RawMessage) (nextResult, error) {
	var context struct {
		Tasks []struct {
			ID        string `json:"id"`
			Key       string `json:"key"`
			Title     string `json:"title"`
			State     string `json:"state"`
			Version   int64  `json:"version"`
			ParentKey string `json:"parent_key"`
			Archived  bool   `json:"archived"`
			Rank      int64  `json:"rank"`
		} `json:"tasks"`
	}
	if json.Unmarshal(raw, &context) != nil {
		return nextResult{}, invalid
	}
	// A new Agent should pick up unclaimed planned work before touching an
	// execution that another session may already own. Callers can still resume
	// their own in-progress ticket explicitly with `wumode start <key>`.
	order := map[string]int{"todo": 0, "in_progress": 1, "blocked": 2, "backlog": 3}
	items := make([]nextTicket, 0, len(context.Tasks))
	for _, task := range context.Tasks {
		if task.Archived || task.Key == "" || strings.TrimSpace(task.Title) == "" {
			continue
		}
		if task.State == "done" || task.State == "cancelled" {
			continue
		}
		if _, ok := order[task.State]; !ok {
			continue
		}
		items = append(items, nextTicket{
			ID: task.ID, Key: task.Key, Title: task.Title, State: task.State,
			Version: task.Version, ParentKey: task.ParentKey,
		})
	}
	// Context.tasks is already in board order; prefer unclaimed work and keep
	// the original order on ties.
	type ranked struct {
		ticket nextTicket
		order  int
		index  int
	}
	rows := make([]ranked, 0, len(items))
	for i, task := range items {
		rows = append(rows, ranked{task, order[task.State], i})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].order != rows[j].order {
			return rows[i].order < rows[j].order
		}
		return rows[i].index < rows[j].index
	})
	total := len(rows)
	if len(rows) > nextTicketLimit {
		rows = rows[:nextTicketLimit]
	}
	items = items[:0]
	for _, row := range rows {
		items = append(items, row.ticket)
	}
	next := `wumode start --new "<title>"`
	if len(items) > 0 && items[0].State == "todo" {
		next = "wumode start " + items[0].Key
	}
	return nextResult{ProjectID: project.String(), Tickets: items, Total: total, Next: next}, nil
}

func nextCommand(p profile, out io.Writer) error {
	response, err := p.call("history", remote.Request{})
	if err != nil {
		return err
	}
	result, err := summarizeNext(p.Project, response.Context)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
