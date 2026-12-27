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

// projectReceipts runs after ticket, session, evidence and facts validation.
// The latest report is only an expansion of the current, digest-bound fact.
func projectReceipts(row remote.Response, ledger remote.Response, facts pack.Facts) ([]pack.Block, error) {
	if row.Ticket == nil || facts.TicketID != row.Ticket.String() {
		return nil, pack.Fail("source_changed")
	}
	if row.State == "in_progress" || row.State == "blocked" {
		p := facts.Progress
		if p == nil || p.Historical || !p.Omitted || row.LatestProgress == "" {
			return nil, nil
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
	for _, k := range slices.Sorted(maps.Keys(out.Evidence)) {
		switch k {
		case "goal.status", "goal.result", "goal.evidence", "goal.gaps", "goal.changes", "goal.decisions", "goal.references":
		default:
			if _, known := facts.Acceptance[k]; !receiptAC.MatchString(k) && (!known || !packLabel.MatchString(k)) {
				continue
			}
		}
		lines = append(lines, receiptText(k)+" · "+receiptText(out.Evidence[k]))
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
