package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

var (
	receiptPR      = regexp.MustCompile(`^https://github\.com/[\w.-]+/[\w.-]+/pull/([1-9][0-9]*)(?:[/?#.]|$)`)
	receiptCommit  = regexp.MustCompile(`^https://github\.com/[\w.-]+/[\w.-]+/commit/([a-f0-9]{7,40})(?:[/?#.]|$)`)
	receiptSHA     = regexp.MustCompile(`^[a-f0-9]{40}$`)
	receiptAC      = regexp.MustCompile(`^AC-[0-9]+$`)
	receiptPrivate = regexp.MustCompile(`(?i)(?:[a-z]:[\\/]|(?:^|[\s"'\x60(=：])(?:/|~[/\\])|@|gh[pousr]_|github[_-]pat[_-]|\bsk-[A-Za-z0-9]|` +
		`[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}|(?:session|device|native|actor|account|user)(?:[_ -]?(?:id|name))?["'\s]*[:=：]|` +
		`(?:authorization|credential|cookie|secret|password|token|api[_-]?key|账号|账户|设备|会话|密码|凭据|令牌)["'\s]*[:=：]|--(?:user|password|token|api-key)\s)`)
)

// Keep references to public changes without rendering the owner, query,
// repository URL or other untrusted links. Hide a sensitive line as a unit.
func receiptText(text string) string {
	if strings.Contains(strings.ToUpper(text), "PRIVATE KEY") {
		return "[已隐藏]"
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		line = inlinePackLink.ReplaceAllStringFunc(line, func(link string) string {
			if m := receiptPR.FindStringSubmatch(link); m != nil {
				return "PR #" + m[1]
			}
			if m := receiptCommit.FindStringSubmatch(link); m != nil {
				return m[1]
			}
			return "[链接已隐藏]"
		})
		if privateLine.MatchString(line) || receiptPrivate.MatchString(line) {
			line = "[已隐藏]"
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

// Historical reports have no current snapshot binding. Only carry a narrow
// change reference from the independently authorized latest_progress field.
// The original facts/progress remains optional background, never current work.
var historicalMerge = regexp.MustCompile(`^PR #([1-9][0-9]{0,17})[ \t]+(?:→|->)[ \t]+(main|master)[ \t]+([a-f0-9]{7,40})(?:[。.,，；;]|$)`)

func historicalProgress(row remote.Response, facts pack.Facts) []pack.Block {
	p := facts.Progress
	if p.Kind != "progress" || p.Source != "agent_report" || p.Outcome != "unknown" || p.ID == "" ||
		p.Snapshot != "" && p.Snapshot != facts.SnapshotID || len(row.LatestProgress) > pack.FactsLimit ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(row.LatestProgress))) != p.Version {
		return nil
	}
	m := historicalMerge.FindStringSubmatch(strings.TrimSpace(receiptText(row.LatestProgress)))
	if m == nil {
		return nil
	}
	return []pack.Block{{ID: "facts/progress", Kind: "progress", Authority: "background", State: "historical",
		Text: fmt.Sprintf("历史进展自报 · 合并线索 PR #%s → %s %s。当前合并、部署及验收状态另查。", m[1], m[2], m[3]),
		Refs: []pack.SourceRef{
			{Source: "hub", ObjectID: p.ID, Version: p.Version, Locator: "facts/progress"},
			{Source: "hub", ObjectID: facts.TicketID, Version: p.Version, Locator: "context.latest_progress"},
		}}}
}

// Some parent receipts store explicitly ordered PR/commit lists in AC text
// rather than structured merges. Report the last listed pair, not the largest
// PR, a later mention of a pilot, or an inferred repository HEAD.
var orderedMerges = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9._-]{0,99})[ \t]+#([1-9][0-9]{0,17}(?:/[1-9][0-9]{0,17})+)[ \t]*依次为[ \t]*([a-f0-9]{7,40}(?:、[a-f0-9]{7,40})+)$`)

func closureTail(lines []string) string {
	var pairs []string
	seen := map[string]bool{}
	for _, line := range lines {
		for _, sentence := range strings.FieldsFunc(line, func(r rune) bool { return r == '。' || r == '\n' || r == '；' }) {
			m := orderedMerges.FindStringSubmatch(strings.TrimSpace(sentence))
			if m == nil {
				continue
			}
			repo := strings.ToLower(m[1])
			prs, commits := strings.Split(m[2], "/"), strings.Split(m[3], "、")
			if seen[repo] || len(prs) != len(commits) || len(pairs) >= 64 {
				return ""
			}
			seen[repo] = true
			last := len(prs) - 1
			pairs = append(pairs, fmt.Sprintf("%s PR #%s → %s", m[1], prs[last], commits[last]))
		}
	}
	if len(pairs) == 0 {
		return ""
	}
	return "收口回执 · 各仓最后一笔合并（按自报清单末项，试点版本仅供对照）：" + strings.Join(pairs, "，") + "。"
}

// projectReceipts runs after ticket, session, evidence and facts validation.
// Current progress requires both snapshot and digest agreement.
func projectReceipts(row remote.Response, ledger remote.Response, facts pack.Facts) ([]pack.Block, error) {
	if row.Ticket == nil || facts.TicketID != row.Ticket.String() {
		return nil, pack.Fail("source_changed")
	}
	if row.State == "in_progress" || row.State == "blocked" {
		p := facts.Progress
		if p == nil || !p.Omitted || row.LatestProgress == "" {
			return nil, nil
		}
		if p.Historical {
			return historicalProgress(row, facts), nil
		}
		if p.Snapshot != facts.SnapshotID || fmt.Sprintf("%x", sha256.Sum256([]byte(row.LatestProgress))) != p.Version {
			return nil, pack.Fail("source_changed")
		}
		if len(row.LatestProgress) > pack.FactsLimit {
			return nil, pack.Fail("envelope_limit")
		}
		return []pack.Block{{ID: "facts/progress", Kind: "progress", Authority: "reported", State: "current", Required: true,
			Text: "进展自报 · " + receiptText(row.LatestProgress),
			Refs: []pack.SourceRef{{Source: "hub", ObjectID: facts.TicketID, Version: p.Version, Locator: "context.latest_progress"}}}}, nil
	}
	if row.State != "done" {
		return nil, nil
	}
	// RecordedOutcomes orders by recorded_at DESC, then ID. Decode at most
	// the first entry. Never look back to a previous run if it cannot be bound.
	var trace struct{ Outcomes [1]json.RawMessage }
	if json.Unmarshal(ledger.Evidence, &trace) != nil {
		return nil, pack.Fail("required_unavailable")
	}
	raw := trace.Outcomes[0]
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > pack.EnvelopeLimit {
		return nil, pack.Fail("envelope_limit")
	}
	var out struct {
		ID, Summary string
		Evidence    map[string]string
		Merges      []remote.Merge
	}
	if json.Unmarshal(raw, &out) != nil {
		return nil, pack.Fail("required_unavailable")
	}
	if out.ID == "" || !slices.ContainsFunc(facts.Records, func(r pack.Fact) bool {
		return r.Kind == "completion" && r.Source == "receipt" && r.ID == out.ID && r.Outcome == "recorded"
	}) {
		return nil, nil
	}
	if len(out.Evidence) > 256 || len(out.Merges) > 64 {
		return nil, pack.Fail("envelope_limit")
	}
	var lines []string
	if strings.TrimSpace(out.Summary) != "" {
		lines = append(lines, receiptText(out.Summary))
	}
	var closureAC []string
	for _, k := range slices.Sorted(maps.Keys(out.Evidence)) {
		switch k {
		case "goal.status", "goal.result", "goal.evidence", "goal.gaps", "goal.changes", "goal.decisions", "goal.references":
		default:
			if _, known := facts.Acceptance[k]; !receiptAC.MatchString(k) && (!known || !packLabel.MatchString(k)) {
				continue
			}
		}
		value := receiptText(out.Evidence[k])
		lines = append(lines, receiptText(k)+" · "+value)
		if len(out.Merges) == 0 && strings.HasPrefix(out.Summary, "Parent closure ·") && receiptAC.MatchString(k) {
			closureAC = append(closureAC, value)
		}
	}
	// Merge receipt fields are historical claims even when separate, current
	// provider verification exists. Exclude branch, workspace and account names.
	hops := 0
	addMerge := func(label string, pr int64, head, result string) error {
		hops++
		if hops > 64 {
			return pack.Fail("envelope_limit")
		}
		if pr <= 0 || !receiptSHA.MatchString(result) || head != "" && !receiptSHA.MatchString(head) {
			return pack.Fail("required_unavailable")
		}
		line := fmt.Sprintf("%s PR #%d · result %s", label, pr, result)
		if head != "" {
			line += " · head " + head
		}
		lines = append(lines, line)
		return nil
	}
	for _, m := range out.Merges {
		if err := addMerge("主仓", m.PR, m.Head, m.Result); err != nil {
			return nil, err
		}
		for _, h := range m.Onward {
			if err := addMerge("后续合并", h.PR, h.Head, h.Result); err != nil {
				return nil, err
			}
		}
		for _, name := range slices.Sorted(maps.Keys(m.Additional)) {
			label := receiptText(name)
			if !packLabel.MatchString(name) {
				label = "[已隐藏]"
			}
			for _, h := range m.Additional[name] {
				if err := addMerge(label, h.PR, h.Head, h.Result); err != nil {
					return nil, err
				}
			}
		}
	}
	if tail := closureTail(closureAC); tail != "" {
		lines = append(lines, tail)
	}
	if len(lines) == 0 {
		return nil, nil
	}
	text := "历史完结回执 · 自报，核验及部署状态另查当前证据\n" + strings.Join(lines, "\n")
	if len(text) > pack.EnvelopeLimit {
		return nil, pack.Fail("envelope_limit")
	}
	return []pack.Block{{ID: "receipt/0", Kind: "receipt", Authority: "reported", State: "historical", Required: true, Text: text,
		Refs: []pack.SourceRef{{Source: "hub", ObjectID: facts.TicketID, Version: fmt.Sprintf("%x", sha256.Sum256([]byte(out.ID+"\x00"+text))), Locator: "evidence.Outcomes[0]"}}}}, nil
}
