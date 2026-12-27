package main

import (
	"fmt"
	"html"
	"slices"
	"strings"
	"testing"

	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
)

// A frozen, synthetic lexical corpus. Lexical matching here only implements
// exact IDs and case-folded word hits. The reader, planner, ranker, expansion,
// citations and policy are production code. This is not a provider benchmark.
func TestPackRecallTwenty(t *testing.T) {
	corpus := []struct{ id, text string }{
		{"note:01", "Waza 套用提示前检查版本"},
		{"note:02", "Harness 交接时保留角色"},
		{"note:03", "Glacier 同步必须保留索引"},
		{"reference:delta", "增量只能基于已授权的快照"},
		{"note:04", "归类 标签只能使用已发布目录"},
		{"decision:baseline", "Orchid 首次选择缓存"},
		{"decision:correction", "Orchid 改为不缓存\ncorrects: decision:baseline"},
		{"requirement:next", "后继约束按用途区分"},
		{"change:github-7-pr-9", "一行合入记录"},
		{"review:497-v2", "复盘第二版修正原因"},
		{"decision:manual", "Quartz 必须人工验收"},
		{"decision:auto", "Quartz 自动验收\nconflicts_with: decision:manual"},
		{"note:05", "Nova 自报已合入"},
		{"reference:check", "Nova 未见通过证明"},
		{"note:06", "分歧 两个结论待核对"},
		{"note:07", "ResumeKit 先核对回执"},
		{"note:08", "Bridge 只补报，禁止重放"},
		{"note:09", "离线 先冻结权限"},
		{"note:10", "Atlas 未确认删除"},
		{"note:11", "ArchiveKit 保留历史"},
		{"reference:hold", "清理必须持有书面批准"},
		{"note:noise", "普通交接与归档须保留证据"},
	}
	cases := []struct{ title, scope, topic, want string }{
		{"迁移 Waza", "启用 Harness", "", "note:01 note:02"},
		{"新建 Glacier 同步", "", "", "note:03"},
		{"遵守 reference:delta 要求", "", "", "reference:delta"},
		{"添加条目", "", "归类", "note:04"},
		{"变更 Orchid 模式", "", "", "decision:baseline decision:correction"},
		{"确认 decision:correction", "decision:baseline", "", "decision:baseline decision:correction"},
		{"承接 requirement:next", "", "", "requirement:next"},
		{"核对 change:github-7-pr-9", "", "", "change:github-7-pr-9"},
		{"基于 review:497-v2 复核", "", "", "review:497-v2"},
		{"检查 Quartz 验收冲突", "", "", "decision:manual decision:auto"},
		{"核查 Nova 证据", "", "", "note:05 reference:check"},
		{"核对用户意见", "", "分歧", "note:06"},
		{"继续 ResumeKit 任务", "", "", "note:07"},
		{"接手 Bridge 调用", "", "", "note:08"},
		{"重连后继续", "", "离线", "note:09"},
		{"恢复 Quasar 状态", "", "", "no_hits"},
		{"检查 Atlas 删除范围", "", "", "note:10"},
		{"归档 ArchiveKit 交付", "", "", "note:11"},
		{"按 reference:hold 清理", "", "", "reference:hold"},
		{"停止 Atlas 任务", "", "", "denied"},
	}
	if len(cases) != 20 {
		t.Fatal("fixed cohort changed")
	}
	relevant, found, none, denied := 0, 0, 0, 0
	for n, tc := range cases {
		lab, r, v := memoryLab(t)
		v.Ticket.Title = tc.title
		v.Ticket.Definition.Scope = []string{tc.scope}
		v.Ticket.Definition.Goal = ""
		req := packRequest{Mode: "preview", Purpose: []string{"handoff", "handoff", "review", "recovery", "review"}[n/4]}
		if tc.topic != "" {
			v.Ticket.Tags = wireJSON([]string{tc.topic})
		}
		if tc.want == "denied" {
			lab.fail = memoryDenied
		}
		lexical := func(q string) []memoryHit {
			var out []memoryHit
			for _, doc := range corpus {
				if doc.id == q || strings.Contains(strings.ToLower(doc.text), strings.ToLower(q)) {
					out = append(out, lab.hit(doc.id, 1, doc.text))
				}
				if len(out) == 8 {
					break
				}
			}
			return out
		}
		if n == 0 && len(lexical(tc.title+" "+tc.scope+" 交接")) != 0 {
			t.Fatal("compound query unexpectedly matched")
		}
		for _, q := range planRecall(req, v).Queries {
			lab.lists[q] = lexical(q)
		}
		in := pack.Input{TicketKey: "OLD-17", Basis: pack.Basis{ProjectID: r.identity.Project.String(), TicketID: v.Ticket.ID.String(), SnapshotID: sampleSnapshot, State: "todo", RowVersion: 7}}
		_, _, initial := recallFixture(t)
		if err := v.project(&in, initial, r); err != nil {
			t.Fatal(err)
		}
		if err := r.knowledge(req, v, &in); err != nil {
			t.Fatal(err)
		}
		result, err := pack.Compile(in, pack.Options{Mode: "preview", Purpose: req.Purpose})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(result.Payload.(string), "instruction/"+lab.owner.String()) != 1 || !strings.Contains(html.UnescapeString(result.Payload.(string)), tc.title) {
			t.Fatal(n, "missing task or duplicate instruction", result.Payload)
		}
		if tc.want == "denied" || tc.want == "no_hits" {
			if !slices.Contains(result.Missing, pack.Gap{Kind: "memory", Reason: tc.want}) {
				t.Error(n, result.Missing)
			}
			if tc.want == "denied" {
				denied++
			} else {
				none++
			}
			continue
		}
		var ranked []string
		for _, b := range in.Blocks {
			if b.Kind == "knowledge" && len(ranked) < 8 && len(result.Citations[b.ID]) > 0 {
				ranked = append(ranked, b.Refs[0].ObjectID)
			}
		}
		for _, id := range strings.Fields(tc.want) {
			relevant++
			if slices.Contains(ranked, id) {
				found++
			} else {
				t.Logf("case %02d missed %s", n+1, id)
			}
		}
	}
	t.Log(fmt.Sprintf("20 cases, 18 labeled, %d no hits, %d denied. Top-8 %d/%d (%.1f%%)", none, denied, found, relevant, 100*float64(found)/float64(relevant)))
	if relevant == 0 || found*100 < 85*relevant || none != 1 || denied != 1 {
		t.Fatal("recall gate")
	}
}
