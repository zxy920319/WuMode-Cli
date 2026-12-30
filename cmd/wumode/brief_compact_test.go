package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCompactBrief(t *testing.T) {
	for _, key := range []string{"", "OLD-17"} {
		h := fixtureHub(t)
		h.reply.ContextChanged = true
		h.reply.LatestProgress = "Bearer sensitive-value"
		var b briefResult
		if key == "" {
			b = briefResult{Source: "board.overview", Verified: summaryFields{"name": "Board", "recent_changes": []any{}}, Gaps: []string{"progress unknown"}}
		} else {
			var err error
			b, err = readBrief(h.project, projectAccess{}, key, h.call)
			if err != nil {
				t.Fatal(err)
			}
		}
		b.Verified["row_version"] = int64(9007199254740993)
		b.Verified["guidance"] = map[string]any{"conflicts": []string{"review first"}, "rules": []string{"keep it"}, "omitted_rules": 2}
		b.Gaps = append(b.Gaps, "unknown future restriction")
		raw, _ := json.Marshal(b)
		var buf bytes.Buffer
		if err := renderView("compact", "brief", raw, nil, &buf); err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"9007199254740993", "unknown future restriction", "keep it", "review first", "omitted_rules", "--format json"} {
			if !strings.Contains(buf.String(), s) {
				t.Fatal(buf.String())
			}
		}
		if key != "" && (!strings.Contains(buf.String(), "Requirements changed") || strings.Contains(buf.String(), "sensitive-value") || strings.Contains(buf.String(), "snapshot_id")) {
			t.Fatal(buf.String())
		}
		if key == "" && (!strings.Contains(buf.String(), "Board") || strings.Contains(buf.String(), "recent_changes")) {
			t.Fatal(buf.String())
		}
	}
}
