package main

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestReceiptProgressDigest(t *testing.T) {
	h := fixtureHub(t)
	row := h.reply
	row.State = "in_progress"
	row.LatestProgress = "Merged https://github.com/private-needle/tool/pull/42 at a123bcd，等待验证\nhttps://github.com/private-needle/tool/commit/abc1234\naccount=private-needle"
	p := &pack.Fact{Kind: "progress", Source: "agent_report", Snapshot: row.Snapshot.String(), Omitted: true, Version: fmt.Sprintf("%x", sha256.Sum256([]byte(row.LatestProgress)))}
	f := pack.Facts{TicketID: row.Ticket.String(), State: row.State, SnapshotID: p.Snapshot, Progress: p}
	blocks, err := projectReceipts(row, remote.Response{}, f)
	if err != nil || len(blocks) != 1 {
		t.Fatal(err)
	}
	b := blocks[0]
	if b.ID != "facts/progress" || b.Authority != "reported" || b.State != "current" || !b.Required || b.Refs[0].Version != p.Version ||
		!strings.Contains(b.Text, "PR #42 at a123bcd，等待验证") || !strings.Contains(b.Text, "abc1234") || !strings.Contains(b.Text, "已隐藏") || strings.Contains(string(wireJSON(b)), "private-needle") {
		t.Fatal("wrong progress attribution or unsafe projection")
	}
	row.LatestProgress += " changed"
	if partial, err := projectReceipts(row, remote.Response{}, f); err == nil || packFailure(err).Code != "source_changed" || len(partial) != 0 {
		t.Fatal("unbound expansion")
	}
	p.Historical = true
	if blocks, err := projectReceipts(row, remote.Response{}, f); err != nil || len(blocks) != 0 {
		t.Fatal("expanded a previous run")
	}
	p.Historical, p.Omitted = false, false
	if blocks, err := projectReceipts(row, remote.Response{}, f); err != nil || len(blocks) != 0 {
		t.Fatal("duplicated visible progress")
	}
}

func TestReceiptProjection(t *testing.T) {
	row := fixtureHub(t).reply
	row.State = "done"
	id := uuid.NewString()
	f := pack.Facts{TicketID: row.Ticket.String(), State: row.State, Records: []pack.Fact{
		{ID: id, Kind: "completion", Source: "receipt", Outcome: "recorded", Historical: true},
		{ID: "old", Kind: "completion", Source: "receipt", Outcome: "recorded", Historical: true},
	}}
	ledger := func(first any) remote.Response {
		return remote.Response{Provenance: "ledger", Evidence: wireJSON(map[string]any{"Ticket": row.Ticket, "TicketKey": row.TicketKey,
			"Outcomes": []any{first, map[string]any{"ID": "old", "Summary": "private-needle"}}})}
	}
	proof := map[string]string{"AC-3": "third", "AC-1": "first", "AC-2": "second", "goal.status": "achieved", "goal.result": "child reviews complete", "goal.evidence": "child PR #17 assessed", "goal.gaps": "deployment pending", "session_id": "private-needle"}
	outcome := map[string]any{"ID": id, "Summary": "Parent closure · status only", "Evidence": proof, "Actor": "private-needle"}
	blocks, err := projectReceipts(row, ledger(outcome), f)
	if err != nil || len(blocks) != 1 {
		t.Fatal(err)
	}
	b := blocks[0]
	if b.Authority != "reported" || b.State != "historical" || b.Kind != "receipt" || !b.Required || b.Refs[0].Locator != "evidence.Outcomes[0]" || strings.Contains(string(wireJSON(b)), "private-needle") {
		t.Fatal("lost attribution or mixed older receipt into parent closure")
	}
	for _, s := range []string{"Parent closure", "AC-1 · first", "AC-2 · second", "AC-3 · third", "goal.result · child reviews complete", "goal.evidence · child PR #17 assessed", "goal.gaps · deployment pending", "goal.status · achieved"} {
		if !strings.Contains(b.Text, s) {
			t.Fatal("missing", s)
		}
	}
	sha := strings.Repeat("a", 40)
	extra := strings.Repeat("b", 40)
	outcome["Merges"] = []remote.Merge{{PR: 27, Result: sha, Contribution: "private-needle", Additional: map[string][]remote.Hop{"Cli": {{PR: 28, Result: extra, Target: "private-needle"}}}}}
	blocks, err = projectReceipts(row, ledger(outcome), f)
	if err != nil || len(blocks) != 1 {
		t.Fatal(err)
	}
	merged := blocks[0]
	if !strings.Contains(merged.Text, "主仓 PR #27") || !strings.Contains(merged.Text, "Cli PR #28") || !strings.Contains(merged.Text, sha) || !strings.Contains(merged.Text, extra) || merged.Refs[0].Version == b.Refs[0].Version || strings.Contains(string(wireJSON(merged)), "private-needle") {
		t.Fatal("wrong cross-repository receipt")
	}
	if selected, _, err := pack.Select(blocks, pack.Options{Format: "markdown", Budget: 64}); err == nil || packFailure(err).Code != "budget_required" || len(selected) != 0 {
		t.Fatal("silent truncation")
	}
	for _, missing := range []string{"", "wrong"} {
		outcome["ID"] = missing
		if got, err := projectReceipts(row, ledger(outcome), f); err != nil || len(got) != 0 {
			t.Fatal("selected unbound receipt or an older run")
		}
	}
	outcome["ID"] = id
	row.State = "todo"
	if got, err := projectReceipts(row, ledger(outcome), f); err != nil || len(got) != 0 {
		t.Fatal("reopened ticket showed obsolete result")
	}
}

func TestReceiptProjectionErrors(t *testing.T) {
	row := fixtureHub(t).reply
	row.State = "done"
	f := pack.Facts{TicketID: row.Ticket.String(), Records: []pack.Fact{{ID: "r", Kind: "completion", Source: "receipt", Outcome: "recorded"}}}
	for _, tc := range []struct {
		code   string
		merges any
	}{
		{"required_unavailable", "private-needle"},
		{"required_unavailable", []remote.Merge{{PR: 7, Result: "private-needle"}}},
		{"envelope_limit", make([]remote.Merge, 65)},
	} {
		ledger := remote.Response{Evidence: wireJSON(map[string]any{"Outcomes": []any{map[string]any{"ID": "r", "Summary": "private-needle", "Merges": tc.merges}}})}
		blocks, err := projectReceipts(row, ledger, f)
		if len(blocks) != 0 || err == nil || packFailure(err).Code != tc.code || strings.Contains(err.Error(), "private-needle") {
			t.Fatal("unbounded or malformed receipt exposed")
		}
	}
}

func TestReceiptPrivacy(t *testing.T) {
	for _, s := range []string{"session_id:private-needle", "device_id=private-needle", "Bearer private-needle", "private-needle@example.test", "C:\\Users\\private-needle", "/home/private-needle", "账号：private-needle", "ghp_private-needle", "cookie=private-needle", "https://host.test/private-needle"} {
		text := receiptText("safe\n" + s + "\nkeep")
		if strings.Contains(text, "private-needle") || !strings.Contains(text, "隐藏") || !strings.HasPrefix(text, "safe\n") || !strings.HasSuffix(text, "\nkeep") {
			t.Fatal("unsafe or unmarked redaction")
		}
	}
}
