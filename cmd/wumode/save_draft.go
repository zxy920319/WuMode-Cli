package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type saveDelta struct {
	Project   uuid.UUID              `json:"project_id"`
	Version   *int64                 `json:"version"`
	Key       uuid.UUID              `json:"request_id"`
	Confirmed bool                   `json:"confirmed"`
	Items     map[string]draftAnswer `json:"items"`
}

func (d saveDelta) matches(v draftView) bool {
	if v.Request == nil || *v.Request != d.Key || v.Version != *d.Version+1 {
		return false
	}
	for k, val := range d.Items {
		if v.Items[k] != val {
			return false
		}
	}
	return true
}

// Read first even on retry. Only a matching receipt, version and all changed
// fields observed on the original project count as a successful save.
func saveProjectDraft(project uuid.UUID, route projectAccess, call packCall, in io.Reader, out io.Writer) error {
	data, err := dailyInput(in)
	var delta saveDelta
	if err != nil || strictInput(data, &delta) != nil || delta.Project != project || project == uuid.Nil || delta.Key == uuid.Nil || delta.Version == nil || *delta.Version < 0 || !delta.Confirmed || len(delta.Items) == 0 {
		return invalid
	}
	for k, item := range delta.Items {
		if !validAnswer(k, item) || privateLine.MatchString(item.Text) || safePackLinks(item.Text) != item.Text {
			return invalid
		}
	}
	who, err := checkReaderFor(project, route, call, "overview")
	if err != nil {
		return err
	}
	if who.Draft != "available" || who.Patch != "available" {
		return fmt.Errorf("draft read %s, update %s. Use the existing owner editor", who.Draft, who.Patch)
	}
	before, err := fetchDraft(who, call)
	if err != nil {
		return fmt.Errorf("draft read %s. Recheck access and project before saving", draftFailure(err))
	}
	conflict := fmt.Errorf("draft conflict. Read brief --intent clarify and review only the changed fields before saving")
	view := before
	if !delta.matches(before) {
		if before.Version != *delta.Version || before.Request != nil && *before.Request == delta.Key {
			return conflict
		}
		for k := range delta.Items {
			if slices.Contains(before.Locked, k) {
				return fmt.Errorf("owner field. Continue in the original editor")
			}
		}
		task, _ := json.Marshal(summaryFields{"items": delta.Items, "confirmed": true})
		r, sendErr := call("manage", remote.Request{Kind: "foundation_patch", Key: delta.Key, Version: *delta.Version, Task: task})
		if sendErr == nil && (r.Session != who.Session || r.Device != who.Device) {
			return errDenied
		}
		if sendErr != nil {
			switch draftFailure(sendErr) {
			case "denied":
				return errDenied
			case "conflict":
				return conflict
			case "not_found":
				return fmt.Errorf("draft not found. Check project or use the owner editor")
			}
		}
		view, err = fetchDraft(who, call)
		if err != nil || !delta.matches(view) {
			if err == nil && view.Version != before.Version {
				return conflict
			}
			return fmt.Errorf("save unconfirmed for %s. Check brief --intent clarify before retrying the identical request", delta.Key)
		}
	}
	after, err := checkReaderFor(project, route, call, "overview")
	if err != nil || after != who {
		return fmt.Errorf("save unconfirmed. Verify original access and request %s before retry", delta.Key)
	}
	return json.NewEncoder(out).Encode(summaryFields{"status": "draft_saved", "project_id": project, "version": view.Version, "request_id": delta.Key, "published": false})
}
