package contextpack

import (
	"encoding/json"
	"strings"
	"testing"
)

func workFixture(t *testing.T, id, revision string) Result {
	t.Helper()
	in := fixture()
	in.TicketKey = "DEMO-" + id
	in.Basis.TicketID = id
	in.Basis.FactsRevision = "checked"
	policy := sample("instruction/p", "Shared restrictions", true)
	policy.Kind, policy.Authority = "instruction", "policy"
	policy.Refs[0].Version = revision
	history := sample("facts/old", strings.Repeat("noise", 999), false)
	history.Kind, history.State = "merge", "historical"
	ancestor := sample("ancestor/p/ac/AC-1", strings.Repeat("范围", 120)+"不得覆盖", true)
	ancestor.Kind = "acceptance"
	in.Blocks = append(in.Blocks, policy, history, ancestor, sample("ac/AC-1", "local requirement", true))
	r, err := Compile(in, Options{Purpose: "work", Mode: "full", Budget: 2048})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWorkSourcesAndScope(t *testing.T) {
	results := []Result{workFixture(t, "1", "2"), workFixture(t, "2", "2"), workFixture(t, "3", "3")}
	keys := []string{"DEMO-1", "DEMO-2", "DEMO-3"}
	view, err := RenderWork(keys, results, 4096, WorkReuse{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(view)
	text := string(raw)
	if strings.Count(text, "Shared restrictions") != 2 || strings.Count(text, "不得覆盖") != 1 || strings.Count(text, "local requirement") != 3 || strings.Contains(text, "noise") || strings.Contains(text, "handoff/") || strings.Contains(text, "snapshot_id") || len(view.Tickets[2].Uses) != 1 || len(view.Tickets[0].Uses) != 2 {
		t.Fatal(text)
	}
	if _, err := RenderWork(keys, results, len([]rune(text)), WorkReuse{}); err == nil || err.Error() != "budget_required" {
		t.Fatal(err)
	}
	results[2].Basis.ProjectID = "different"
	if _, err := RenderWork(keys, results, 4096, WorkReuse{}); err == nil {
		t.Fatal("cross-project output")
	}
	results[2].Basis.ProjectID = results[0].Basis.ProjectID
	results[2].Basis.MemoryCommit = "v2"
	results[1].Basis.MemoryCommit = "v1"
	if _, err := RenderWork(keys, results, 4096, WorkReuse{}); err == nil {
		t.Fatal("mixed charter versions")
	}
}

func TestWorkNeverSilentlyDropsRequiredBlocks(t *testing.T) {
	in := fixture()
	in.Basis.FactsRevision = "v1"
	in.Blocks = append(in.Blocks, sample("ac/AC-1", strings.Repeat("a", 2048), true))
	for _, tc := range []struct {
		budget  int
		missing []Gap
		want    string
	}{{512, nil, "budget_required"}, {4096, []Gap{{Kind: "spec", Reason: "missing_reference"}}, "required_unavailable"}} {
		in.Missing = tc.missing
		if _, err := Compile(in, Options{Mode: "full", Purpose: "work", Budget: tc.budget}); err == nil || err.Error() != tc.want {
			t.Fatal(err)
		}
	}
}
