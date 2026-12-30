package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"io"
)

type reviewRef struct {
	ID       uuid.UUID
	Revision int64
}
type correctionDigest struct {
	Project uuid.UUID `json:"project_id"`
	Version int       `json:"version"`
	Groups  []struct {
		Suggestion string `json:"suggestion"`
		Route      string `json:"route"`
		Sources    []struct {
			reviewRef
			Decisions []struct {
				ID      uuid.UUID
				Version int64
				Kind    string
			}
		}
	} `json:"groups"`
}

func correctionReferences(raw []byte) (map[uuid.UUID]int64, error) {
	outer, e := businessFields(raw)
	if e != nil || len(outer) != 1 {
		return nil, invalid
	}
	input, e := businessFields(outer["input"])
	if e != nil || len(input) != 1 {
		return nil, invalid
	}
	var refs []json.RawMessage
	if json.Unmarshal(input["corrections"], &refs) != nil || len(refs) == 0 || len(refs) > 8 {
		return nil, invalid
	}
	want := map[uuid.UUID]int64{}
	for _, raw := range refs {
		fields, e := businessFields(raw)
		var ref reviewRef
		if e != nil || len(fields) != 2 || json.Unmarshal(raw, &ref) != nil || ref.ID == uuid.Nil || ref.Revision <= 0 || want[ref.ID] > 0 {
			return nil, invalid
		}
		want[ref.ID] = ref.Revision
	}
	return want, nil
}
func verifyCorrectionDigest(data []byte, project uuid.UUID, want map[uuid.UUID]int64) (correctionDigest, error) {
	var d correctionDigest
	if json.Unmarshal(data, &d) != nil || d.Project != project || d.Version != 1 || len(d.Groups) == 0 {
		return correctionDigest{}, errDenied
	}
	seen := map[uuid.UUID]bool{}
	for _, g := range d.Groups {
		switch g.Suggestion {
		case "observe", "one_case_only", "unstructured", "review_existing", "review_merge", "review_revision_or_retirement":
		default:
			return correctionDigest{}, invalid
		}
		switch g.Route {
		case "none", "lesson", "principle", "skill", "test":
		default:
			return correctionDigest{}, invalid
		}
		if len(g.Sources) == 0 {
			return correctionDigest{}, invalid
		}
		for _, r := range g.Sources {
			if seen[r.ID] || r.Revision <= 0 || want[r.ID] != r.Revision || len(r.Decisions) > 16 {
				return correctionDigest{}, errDenied
			}
			seen[r.ID] = true
			for _, v := range r.Decisions {
				if v.ID == uuid.Nil || v.Version < 1 {
					return correctionDigest{}, invalid
				}
				switch v.Kind {
				case "candidate", "deferred", "rejected", "approved", "action", "implemented", "unknown", "effective", "unchanged", "regressed":
				default:
					return correctionDigest{}, invalid
				}
			}
		}
	}
	if len(seen) != len(want) {
		return correctionDigest{}, errDenied
	}
	return d, nil
}

func correctionReview(p profile, device uuid.UUID, raw []byte, out io.Writer) error {
	refs, err := correctionReferences(raw)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err = queryCapabilities(p, device, &buf); err != nil {
		return err
	}
	var caps capabilityResult
	if json.Unmarshal(buf.Bytes(), &caps) != nil || caps.Context.Project != p.Project || caps.Session == uuid.Nil || caps.Device == uuid.Nil {
		return errDenied
	}
	op := caps.Context.Operations["workspace.retro_get"]
	if op.Target != "project" || op.Status != "available" && op.Status != "conditional" {
		return fmt.Errorf("review unavailable: check Hub support and access")
	}
	req, err := businessRequest([]string{"workspace.retro_get"}, bytes.NewReader(raw))
	if err != nil || req.Key != uuid.Nil {
		return invalid
	}
	r, err := p.call("manage", req)
	if err != nil {
		return err
	}
	if r.Session != caps.Session || r.Device != caps.Device {
		return errDenied
	}
	d, err := verifyCorrectionDigest(r.Context, p.Project, refs)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(d)
}
