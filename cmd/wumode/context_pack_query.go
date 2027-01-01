package main

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var documentLink = regexp.MustCompile(`\b(?:reference|knowledge|concept|decision|lesson|review|retrospective|change|requirement|spec|fact|record|guide|note):[a-zA-Z0-9][a-zA-Z0-9_.-]*`)
var documentID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*:[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,190}$`)
var toolWord = regexp.MustCompile(`\b[A-Z][a-zA-Z0-9_+#-]{2,31}\b`)
var topicLabel = regexp.MustCompile(`^[\pL\pN\pM_+# -]{1,64}$`)

// QueryPlan has four slots shared by explicit references, short terms and
// purpose. Only public ticket fields and caller-supplied topics enter it.
type QueryPlan struct {
	Queries  []string
	Explicit map[string]bool
}

func planRecall(req packRequest, v packView) QueryPlan {
	plan := QueryPlan{Explicit: map[string]bool{}}
	add := func(term string) {
		term = strings.TrimSpace(term)
		if term != "" && len(plan.Queries) < 4 && utf8.RuneCountInString(term) <= 64 && !slices.ContainsFunc(plan.Queries, func(s string) bool { return strings.EqualFold(s, term) }) {
			plan.Queries = append(plan.Queries, term)
		}
	}
	clean := func(s string) string { return packURL.ReplaceAllString(privateLine.ReplaceAllString(s, ""), "") }
	t := v.Ticket
	fields := []string{t.Title, t.Definition.Goal, strings.Join(t.Definition.Scope, "\n"), t.Definition.Description}
	for _, a := range t.Definition.Acceptance {
		fields = append(fields, a.Text)
	}
	for _, id := range documentLink.FindAllString(clean(strings.Join(fields, "\n")), -1) {
		id = strings.TrimRight(id, ".")
		if id == charterID {
			continue
		}
		add(id)
		if slices.Contains(plan.Queries, id) {
			plan.Explicit[id] = true
		}
	}
	for _, topic := range req.Topics {
		add(topic)
	}
	// Work reads include explicit references and requested topics. Do not start
	// broad searches for incidental tool names, tags or handoff terms.
	if req.Purpose == "work" {
		return plan
	}
	var tags []string
	if json.Unmarshal(t.Tags, &tags) == nil {
		for _, tag := range tags {
			if topicLabel.MatchString(tag) {
				add(tag)
			}
		}
	}
	for _, field := range []string{t.Title, strings.Join(t.Definition.Scope, "\n")} {
		for _, term := range toolWord.FindAllString(clean(field), -1) {
			if !ticketKeyPattern.MatchString(term) && !slices.Contains([]string{"CLI", "API", "Hub", "Git", "The", "For", "Use", "Add", "Fix", "Test", "Update", "Count"}, term) {
				add(term)
				break
			}
		}
	}
	if len(plan.Queries) > 0 {
		add(map[string]string{"handoff": "交接", "resume": "继续", "recovery": "恢复", "review": "复盘"}[req.Purpose])
	}
	return plan
}

type memoryOrigin struct {
	Scope      string
	Project    string `json:"project_id"`
	Space      string `json:"space_id"`
	Repository string `json:"repository_id"`
}
type memoryHit struct {
	Document string `json:"document_id"`
	Chunk    string `json:"chunk_id"`
	Start    int    `json:"start_line"`
	End      int    `json:"end_line"`
	Origin   memoryOrigin
}
type rankedHit struct {
	memoryHit
	direct bool
	score  int64
}

func (p QueryPlan) rank(lists [][]memoryHit) ([]rankedHit, error) {
	entries := map[string]rankedHit{}
	// Exact scaled reciprocal ranks prevent roundoff from breaking ties
	// when the same ranks occur in opposite query orders.
	const scale int64 = 61 * 62 * 63 * 64 * 65 * 66 * 67 * 68
	for _, list := range lists {
		seen := map[string]bool{}
		if len(list) > 8 {
			return nil, memoryInvalid
		}
		for i, h := range list {
			e, ok := entries[h.Chunk]
			if ok && h != e.memoryHit {
				return nil, memoryChanged
			}
			if seen[h.Chunk] {
				continue
			}
			seen[h.Chunk] = true
			e.memoryHit = h
			e.direct = p.Explicit[h.Document]
			e.score += scale / int64(61+i)
			entries[h.Chunk] = e
		}
	}
	var out []rankedHit
	for _, e := range entries {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b rankedHit) int {
		if a.direct != b.direct {
			if a.direct {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.Document, b.Document), cmp.Compare(a.Start, b.Start), cmp.Compare(a.Chunk, b.Chunk))
	})
	counts := map[string]int{}
	selected := []rankedHit{}
	for _, h := range out {
		if counts[h.Document] >= 2 {
			continue
		}
		counts[h.Document]++
		selected = append(selected, h)
		if len(selected) == 12 {
			break
		}
	}
	return selected, nil
}
