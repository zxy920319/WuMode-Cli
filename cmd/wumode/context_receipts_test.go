package main

import (
	"crypto/sha256"
	"encoding/json"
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

func TestHistoricalProgressMergeReference(t *testing.T) {
	row := fixtureHub(t).reply
	row.State = "blocked"
	sha := strings.Repeat("a", 40)
	row.LatestProgress = "https://github.com/private-needle/repo/pull/42 → main " + sha + "。private-needle"
	p := &pack.Fact{ID: uuid.NewString(), Kind: "progress", Source: "agent_report", Outcome: "unknown", Historical: true, Omitted: true}
	f := pack.Facts{TicketID: row.Ticket.String(), State: row.State, SnapshotID: row.Snapshot.String(), Progress: p}
	read := func() []pack.Block {
		t.Helper()
		b, err := projectReceipts(row, remote.Response{}, f)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	bind := func() { p.Version = fmt.Sprintf("%x", sha256.Sum256([]byte(row.LatestProgress))) }
	bind()
	blocks := read()
	if len(blocks) != 1 {
		t.Fatal("missing historical PR and commit")
	}
	b := blocks[0]
	if b.ID != "facts/progress" || b.Authority != "background" || b.State != "historical" || b.Required || !strings.Contains(b.Text, "PR #42") || !strings.Contains(b.Text, sha) || strings.Contains(string(wireJSON(b)), "private-needle") || len(b.Refs) != 2 || b.Refs[0].ObjectID != p.ID || b.Refs[1].Version != p.Version {
		t.Fatal("wrong authority, attribution or redaction")
	}
	row.LatestProgress += " changed"
	if len(read()) != 0 {
		t.Fatal("stale digest")
	}
	bind()
	p.Snapshot = uuid.NewString()
	if len(read()) != 0 {
		t.Fatal("conflicting snapshot")
	}
	p.Snapshot = ""
	for _, text := range []string{"PR #1 → main " + sha + "z", "PR #22 → main " + sha + " token=private-needle", "PR #91 pending", "不应合并 PR #99 → main " + sha, "PR #7 → main arbitrary"} {
		row.LatestProgress = text
		bind()
		if len(read()) != 0 {
			t.Fatal("projected an unsafe or ambiguous hint")
		}
	}
}

func TestClosureMergeOrder(t *testing.T) {
	row := fixtureHub(t).reply
	row.State = "done"
	f := pack.Facts{TicketID: row.Ticket.String(), State: row.State, Records: []pack.Fact{{ID: "r", Kind: "completion", Source: "receipt", Outcome: "recorded", Historical: true}}}
	read := func(text string, merges []remote.Merge) string {
		t.Helper()
		out := map[string]any{"ID": "r", "Summary": "Parent closure · status only", "Evidence": map[string]string{"AC-1": text, "AC-2": "试点 Core aaaaaaa、App ccccccc。未部署。"}, "Merges": merges}
		b, err := projectReceipts(row, remote.Response{Evidence: wireJSON(map[string]any{"Outcomes": []any{out}})}, f)
		if err != nil || len(b) != 1 || b[0].Authority != "reported" || b[0].State != "historical" {
			t.Fatal("receipt lost attribution")
		}
		return b[0].Text
	}
	pairs := "Core #39/21 依次为 aaaaaaa、bbbbbbb。App #55/77 依次为 ccccccc、ddddddd。"
	got := read("逐项核对。"+pairs, nil)
	for _, s := range []string{"Core PR #21 → bbbbbbb", "App PR #77 → ddddddd", pairs, "试点 Core aaaaaaa、App ccccccc。未部署。"} {
		if !strings.Contains(got, s) {
			t.Fatal("missing", s)
		}
	}
	for _, s := range []string{"Core #5/7 依次为 aaaaaaa。", "Core #5/7 依次为 aaaaaaa、zzzzzzz。", "试点 Core #5/7 依次为 aaaaaaa、bbbbbbb。", pairs + " token=private-needle", pairs + pairs} {
		if strings.Contains(read(s, nil), "清单末项") {
			t.Fatal("ambiguous receipt promoted")
		}
	}
	if strings.Contains(read(pairs, []remote.Merge{{PR: 91, Result: strings.Repeat("e", 40)}}), "清单末项") {
		t.Fatal("free text competing with structured merges")
	}
}

func TestHistoricalProgressPreviewKeepsBlockGap(t *testing.T) {
	fixture := handoffFixture(t)
	progress := "PR #52 → main a1b2c3d。Do not expose private-needle"
	call := func(action string, q remote.Request) (remote.Response, error) {
		row, err := fixture(action, q)
		switch action {
		case "context":
			row.State = "blocked"
			row.LatestProgress = progress
		case "context-facts":
			var f pack.Facts
			if json.Unmarshal(row.Context, &f) != nil {
				t.Fatal("fixture")
			}
			f.State = "blocked"
			f.Next = "check_block"
			f.Progress.Snapshot = ""
			f.Progress.Historical = true
			f.Progress.Omitted = true
			f.Progress.Summary = ""
			f.Progress.Version = fmt.Sprintf("%x", sha256.Sum256([]byte(progress)))
			f.Availability["progress"] = "unknown"
			row.Context = wireJSON(f)
		}
		return row, err
	}
	req := packRequest{Key: "OLD-17", Mode: "preview", Format: "markdown", Memory: "off"}
	view, err := readPack(req, fixtureHub(t).project, projectAccess{}, call)
	if err != nil {
		t.Fatal(err)
	}
	text := view.Payload.(string)
	if view.Status != "partial" || len(view.Citations["facts/progress"]) != 2 || strings.Count(text, "PR #52") != 1 || !strings.Contains(text, "a1b2c3d") || strings.Contains(text, "private-needle") {
		t.Fatal("missing or unsafe historical hint, or lost block gap")
	}
	req.Mode = "full"
	if _, err := readPack(req, fixtureHub(t).project, projectAccess{}, call); err == nil || packFailure(err).Code != "required_unavailable" {
		t.Fatal("history cannot satisfy a missing current block", err)
	}
}
