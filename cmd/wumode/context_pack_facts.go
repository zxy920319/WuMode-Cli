package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Decode only identifiers used to reconcile the ledger against the
// server's projection. Never render trace summaries, legacy data or actors.
type packTrace struct {
	Ticket     uuid.UUID
	TicketKey  string
	Steps      []struct{ Snapshot, Execution, Digest string }
	Deliveries []struct {
		Completion, Execution, Digest string
		Current                       bool
		Git                           struct{ Snapshot, Result string }
	}
	Outcomes     []struct{ ID string }
	Observations []struct {
		ID, Source  string
		Observation struct {
			Dimension, Outcome, Digest string
			Subject                    struct{ ProjectID, TicketID, ExecutionID, SnapshotID, SnapshotSHA256, Commit string }
		}
	}
}

var factRef = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,120}$`)

func (r packReader) factRead(action string, initial remote.Response, report uuid.UUID) (remote.Response, error) {
	var zero remote.Response
	q := remote.Request{Ticket: *initial.Ticket}
	switch action {
	case "context-facts":
		if !r.identity.Facts {
			return zero, errDenied
		}
		q.Version = initial.Version
		q.Snapshot = *initial.Snapshot
		if report != uuid.Nil {
			q.Kind = "report"
			q.Object = report
		}
	case "evidence":
		if !r.identity.Ledger || report != uuid.Nil {
			return zero, errDenied
		}
	default:
		return zero, errDenied
	}
	out, err := r.call(action, q)
	if err != nil {
		return zero, err
	}
	if out.Session != r.identity.Session || out.Device != r.identity.Device || out.Ticket == nil || *out.Ticket != q.Ticket || out.TicketKey != "" && out.TicketKey != initial.TicketKey {
		return zero, errDenied
	}
	if out.Snapshot != nil && *out.Snapshot != *initial.Snapshot || out.Version != 0 && out.Version != initial.Version {
		return zero, pack.Fail("source_changed")
	}
	return out, nil
}
func (r packReader) loadFacts(initial remote.Response, report uuid.UUID) (pack.Facts, error) {
	var f pack.Facts
	res, err := r.factRead("context-facts", initial, report)
	if err != nil {
		return f, err
	}
	if len(res.Context) > pack.FactsLimit || json.Unmarshal(res.Context, &f) != nil || f.Schema != pack.FactsSchema {
		return f, pack.Fail("unsupported_version")
	}
	if _, err = time.Parse(time.RFC3339Nano, f.AsOf); err != nil || !validChunk.MatchString(f.Revision) {
		return f, pack.Fail("required_unavailable")
	}
	if f.TicketID != initial.Ticket.String() || f.SnapshotID != initial.Snapshot.String() || f.RowVersion != initial.Version || f.State != initial.State {
		return f, pack.Fail("source_changed")
	}
	for _, s := range []string{f.Execution, f.Base, f.Next, f.Stop} {
		if !factRef.MatchString(s) {
			return f, pack.Fail("required_unavailable")
		}
	}
	if initial.Execution != nil && initial.Execution.String() != f.Execution && !initial.ContextChanged {
		return f, pack.Fail("source_changed")
	}
	return f, nil
}

type checkedFacts struct {
	compact  pack.Facts
	outcomes [32]byte
}

// The facts revision does not cover the receipt body or additional repositories.
// Compare the authorized outcome list independently, including additions.
func outcomeVersion(row, ledger remote.Response) ([32]byte, error) {
	var data struct {
		Ticket    uuid.UUID
		TicketKey string
		Outcomes  json.RawMessage
	}
	if ledger.Provenance != "ledger" || json.Unmarshal(ledger.Evidence, &data) != nil ||
		data.Ticket != *row.Ticket || data.TicketKey != row.TicketKey {
		return [32]byte{}, errDenied
	}
	return sha256.Sum256(data.Outcomes), nil
}

func (r packReader) confirmFacts(row remote.Response, first checkedFacts) error {
	if first.outcomes != ([32]byte{}) {
		ledger, err := r.factRead("evidence", row, uuid.Nil)
		if err != nil {
			return err
		}
		version, err := outcomeVersion(row, ledger)
		if err != nil {
			return err
		}
		if version != first.outcomes {
			return pack.Fail("source_changed")
		}
	}
	last, err := r.loadFacts(row, uuid.Nil)
	if err != nil {
		return err
	}
	// as_of is a read timestamp. Never compare it as a revision.
	last.AsOf = first.compact.AsOf
	if !reflect.DeepEqual(first.compact, last) {
		return pack.Fail("source_changed")
	}
	return nil
}

func (r packReader) projectFacts(req packRequest, row remote.Response, v packView, in *pack.Input) (*checkedFacts, error) {
	compact, err := r.loadFacts(row, uuid.Nil)
	var ledger remote.Response
	if err == nil {
		ledger, err = r.factRead("evidence", row, uuid.Nil)
	}
	if err != nil {
		if req.Mode != "full" && (errors.Is(err, coreHTTPError(404)) || errors.Is(err, coreHTTPError(422)) || errors.Is(err, coreHTTPError(503)) || errors.Is(err, errCoreConnection)) {
			gap(in, "facts", memoryReason(err))
			return nil, nil
		}
		if errors.Is(err, coreHTTPError(422)) {
			return nil, pack.Fail("required_unavailable")
		}
		return nil, err
	}
	var trace packTrace
	if ledger.Provenance != "ledger" || json.Unmarshal(ledger.Evidence, &trace) != nil || trace.Ticket != *row.Ticket || trace.TicketKey != row.TicketKey {
		return nil, errDenied
	}
	if err = trace.match(compact, v); err != nil {
		return nil, err
	}
	f := compact
	if p := f.Progress; req.Mode == "full" && p != nil && p.Omitted && !p.Historical {
		id, err := uuid.Parse(p.ID)
		if err != nil || id == uuid.Nil {
			return nil, pack.Fail("required_unavailable")
		}
		expanded, err := r.loadFacts(row, id)
		if err != nil {
			return nil, err
		}
		x := expanded.Progress
		if expanded.Revision != compact.Revision || x == nil || x.ID != p.ID || x.Version != p.Version || x.Snapshot != p.Snapshot || x.Historical || x.Kind != p.Kind || x.Source != p.Source || x.Outcome != p.Outcome {
			return nil, pack.Fail("source_changed")
		}
		if !x.Omitted {
			if fmt.Sprintf("%x", sha256.Sum256([]byte(x.Summary))) != p.Version {
				return nil, pack.Fail("source_changed")
			}
			f.Progress = x
		}
	}
	in.Blocks = slices.DeleteFunc(in.Blocks, func(b pack.Block) bool { return b.ID == "limits" || b.ID == "report" })
	start := len(in.Blocks)
	// The review stamp binds the real execution. Project only the verified
	// relationship. Keep the original in compact for the final consistency read.
	display := f
	if req.Purpose == "work" && row.State == "in_progress" && row.Assigned &&
		!row.ContextChanged && row.Execution != nil && *row.Execution != uuid.Nil && row.Execution.String() == f.Execution {
		display.Execution = "current"
	}
	if err = pack.ApplyFacts(in, display); err != nil {
		return nil, err
	}
	for j := start; j < len(in.Blocks); j++ {
		b := &in.Blocks[j]
		if privateLine.MatchString(b.Text) {
			gap(in, "facts", "redacted")
			b.Text = privateLine.ReplaceAllString(b.Text, "[已隐藏]")
		}
		b.Text = safePackLinks(b.Text)
	}
	extra, err := projectReceipts(row, ledger, f)
	if err != nil {
		return nil, err
	}
	checked := &checkedFacts{compact: compact}
	if row.State == "done" {
		checked.outcomes, err = outcomeVersion(row, ledger)
		if err != nil {
			return nil, err
		}
	}
	for _, block := range extra {
		if block.ID == "facts/progress" {
			in.Blocks = slices.DeleteFunc(in.Blocks, func(b pack.Block) bool { return b.ID == block.ID })
		}
		in.Blocks = append(in.Blocks, block)
	}
	return checked, nil
}

func (t packTrace) match(f pack.Facts, v packView) error {
	drift := pack.Fail("source_changed")
	if len(f.Acceptance) != len(v.Ticket.Definition.Acceptance) {
		return drift
	}
	for _, a := range v.Ticket.Definition.Acceptance {
		id := f.Acceptance[a.ID]
		if id != "unknown" && !slices.ContainsFunc(f.Records, func(x pack.Fact) bool {
			return x.ID == id && !x.Historical && (x.Criterion == "" || x.Criterion == a.ID)
		}) {
			return drift
		}
	}
	execution := f.Execution
	if execution == "unknown" {
		execution = ""
	}
	// Acknowledgement can move the applicable snapshot without rewriting
	// the execution's original step. Check both against the same ledger.
	digest := ""
	foundExecution := execution == ""
	for _, s := range t.Steps {
		if s.Snapshot == f.SnapshotID {
			if digest != "" && digest != s.Digest {
				return drift
			}
			digest = s.Digest
		}
		if s.Execution == execution {
			foundExecution = true
		}
	}
	if !foundExecution || !validChunk.MatchString(digest) {
		return drift
	}
	for _, p := range []*pack.Fact{f.Block, f.Progress} {
		if p == nil {
			continue
		}
		if !factRef.MatchString(p.ID) || !factRef.MatchString(p.Version) || p.Source != "agent_report" || p.Outcome != "unknown" || p.Kind != "progress" && p.Kind != "block" || !p.Historical && p.Snapshot != f.SnapshotID {
			return drift
		}
		if p.Omitted && p.Summary != "" || !p.Omitted && fmt.Sprintf("%x", sha256.Sum256([]byte(p.Summary))) != p.Version {
			return drift
		}
	}
	for _, rec := range f.Records {
		if !factRef.MatchString(rec.ID) || !factRef.MatchString(rec.Version) || !packLabel.MatchString(rec.Kind) || !packLabel.MatchString(rec.Source) || !packLabel.MatchString(rec.Outcome) || rec.Criterion != "" && !packLabel.MatchString(rec.Criterion) {
			return drift
		}
		if rec.Supersedes != "" && !factRef.MatchString(rec.Supersedes) || rec.RelatedTicket != "" && !factRef.MatchString(rec.RelatedTicket) {
			return drift
		}
		if rec.Historical {
			continue
		}
		if rec.Snapshot != "" && rec.Snapshot != f.SnapshotID {
			return drift
		}
		switch rec.Kind {
		case "completion":
			if !slices.ContainsFunc(t.Outcomes, func(e struct{ ID string }) bool { return e.ID == rec.ID }) {
				return drift
			}
		case "merge":
			ok := false
			for _, d := range t.Deliveries {
				if d.Completion == rec.ID && d.Current && d.Git.Snapshot == f.SnapshotID && d.Git.Result == rec.Version {
					ok = true
					break
				}
			}
			if !ok {
				return drift
			}
		case "criterion":
			if rec.Source != "agent_report" || rec.Criterion == "" || f.Acceptance[rec.Criterion] == "" {
				return drift
			}
		case "delivery":
			if rec.Source != "release_result" {
				return drift
			}
		case "requirement_link":
			if rec.Source != "requirement_decision" {
				return drift
			}
		default:
			ok := false
			for _, e := range t.Observations {
				o := e.Observation
				s := o.Subject
				if rec.ID != e.ID && rec.ID != fmt.Sprintf("ref:%x", sha256.Sum256([]byte(e.ID))) {
					continue
				}
				if s.ProjectID != v.Ticket.Project.String() || s.TicketID != f.TicketID {
					return errDenied
				}
				if s.SnapshotID != f.SnapshotID || s.SnapshotSHA256 != digest || o.Digest != rec.Version || o.Dimension != rec.Kind || o.Outcome != rec.Outcome || e.Source != rec.Source {
					return drift
				}
				if s.Commit == "" {
					ok = s.ExecutionID == execution
				} else {
					for _, d := range t.Deliveries {
						if d.Current && d.Git.Snapshot == s.SnapshotID && d.Git.Result == s.Commit && d.Execution == s.ExecutionID && d.Digest == s.SnapshotSHA256 {
							ok = true
							break
						}
					}
				}
				break
			}
			if !ok {
				return drift
			}
		}
	}
	return nil
}
