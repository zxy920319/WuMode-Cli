package main

import (
	"encoding/json"
	"strings"
	"testing"

	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestLegacyGoalIsTitleHintOnly(t *testing.T) {
	for _, mode := range []string{"preview", "full"} {
		fixture := handoffFixture(t)
		call := func(action string, q remote.Request) (remote.Response, error) {
			row, err := fixture(action, q)
			if action == "context" {
				var view packView
				if json.Unmarshal(row.Context, &view) != nil {
					t.Fatal("fixture")
				}
				view.Ticket.Title = "A legacy ticket"
				view.Ticket.Definition.Goal = "  "
				row.Context = wireJSON(view)
			}
			return row, err
		}
		got, err := readPack(packRequest{Key: "OLD-17", Mode: mode, Format: "json", Memory: "off"}, fixtureHub(t).project, projectAccess{}, call)
		if err != nil {
			t.Fatal(mode, err)
		}
		var blocks []pack.Block
		if json.Unmarshal(wireJSON(got.Payload), &blocks) != nil {
			t.Fatal("blocks")
		}
		found := false
		for _, b := range blocks {
			if b.ID == "goal" {
				found = b.Authority == "background" && strings.Contains(b.Text, "标题线索") && strings.Contains(b.Text, "A legacy ticket") && b.Refs[0].Locator == "ticket/title"
			}
		}
		if !found {
			t.Fatal("legacy title promoted or dropped")
		}
	}
}

func TestClosedReceiptRecheckedBeforeReturn(t *testing.T) {
	for _, scenario := range []string{"drift", "denied", "stable"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := handoffFixture(t)
			count := 0
			call := func(action string, q remote.Request) (remote.Response, error) {
				row, err := fixture(action, q)
				switch action {
				case "context":
					row.State = "done"
				case "context-facts":
					var f pack.Facts
					if json.Unmarshal(row.Context, &f) != nil {
						t.Fatal("fixture")
					}
					f.State = "done"
					row.Context = wireJSON(f)
				case "evidence":
					count++
					if count%2 == 0 {
						if scenario == "denied" {
							return row, coreHTTPError(403)
						}
						if scenario == "drift" {
							var data map[string]any
							if json.Unmarshal(row.Evidence, &data) != nil {
								t.Fatal("fixture")
							}
							data["Outcomes"] = []any{map[string]string{"ID": "late", "Summary": "private-canary"}}
							row.Evidence = wireJSON(data)
						}
					}
				}
				return row, err
			}
			got, err := readPack(packRequest{Key: "OLD-17", Mode: "preview", Memory: "off"}, fixtureHub(t).project, projectAccess{}, call)
			if scenario == "stable" {
				if err != nil || count != 2 {
					t.Fatal(err, count)
				}
				return
			}
			want := "access_denied"
			wantReads := 2
			if scenario == "drift" {
				want = "source_changed"
				wantReads = 4
			}
			if err == nil || packFailure(err).Code != want || got.Payload != nil || count != wantReads {
				t.Fatal(err, count)
			}
		})
	}
}
