package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestSaveDraftGuide(t *testing.T) {
	var out bytes.Buffer
	if err := guideCommand([]string{"save-draft"}, &out); err != nil || !strings.Contains(out.String(), "project save-draft") || !strings.Contains(out.String(), "request_id") {
		t.Fatal(err)
	}
}

func TestSaveProjectDraft(t *testing.T) {
	for _, tc := range []string{"save", "lost", "unconfirmed", "offline", "revoked", "conflict", "locked", "stale", "wrong_project", "invalid", "mismatch", "legacy", "session_change"} {
		t.Run(tc, func(t *testing.T) {
			h := fixtureHub(t)
			version := int64(0)
			d := saveDelta{h.project, &version, uuid.New(), true, map[string]draftAnswer{"boundary": {"Laundry only", "accept", "manual"}, "review": {"", "defer", "manual"}}}
			v := draftView{Project: h.project, Items: map[string]draftAnswer{}, Locked: []string{}}
			switch tc {
			case "unconfirmed":
				d.Confirmed = false
			case "locked":
				v.Locked = []string{"boundary"}
				v.Version = 1
				version = 1
			case "stale":
				v.Version = 1
			case "wrong_project":
				d.Project = uuid.New()
			case "invalid":
				d.Items["boundary"] = draftAnswer{"guess", "accept", "suggestion"}
			}
			writes := 0
			call := func(action string, q remote.Request) (remote.Response, error) {
				r := remote.Response{Device: h.device, Session: h.session}
				switch action + "/" + q.Kind {
				case "status/":
					return h.call(action, q)
				case "manage/capabilities":
					ops := map[string]capabilityOperation{"board.overview": {Status: "available", Entry: "overview", Target: "project"}}
					if tc != "legacy" {
						for _, k := range []string{"foundation_draft", "foundation_patch"} {
							ops["projects."+k] = capabilityOperation{Status: "available", Entry: "manage " + k, Target: "project"}
						}
					}
					if tc == "session_change" && writes > 0 {
						r.Session = uuid.New()
					}
					r.Context = wireJSON(capabilityCatalog{Protocol: 1, Workspace: h.workspace, Project: h.project, Actor: h.actor, Operations: ops})
				case "manage/foundation_draft":
					if tc == "revoked" && writes > 0 {
						return r, coreHTTPError(403)
					}
					r.Context = wireJSON(v)
				case "manage/foundation_patch":
					writes++
					if q.Key != d.Key || q.Version != version || q.Ticket != uuid.Nil {
						t.Fatal(q)
					}
					if tc == "conflict" {
						return r, coreHTTPError(409)
					}
					if tc == "offline" {
						return r, errOffline
					}
					var p struct {
						Items     map[string]draftAnswer
						Confirmed bool
					}
					if json.Unmarshal(q.Task, &p) != nil || !p.Confirmed || len(p.Items) != 2 {
						t.Fatal("payload")
					}
					v.Version++
					v.Request = &q.Key
					v.Items = p.Items
					if tc == "mismatch" {
						v.Items["boundary"] = draftAnswer{"other", "accept", "manual"}
					}
					if tc == "lost" {
						return r, errOffline
					}
					r.Context = wireJSON(v)
				default:
					t.Fatal(action, q.Kind)
				}
				return r, nil
			}
			run := func() error {
				var out bytes.Buffer
				err := saveProjectDraft(h.project, projectAccess{}, call, bytes.NewReader(wireJSON(d)), &out)
				if err == nil && (!strings.Contains(out.String(), `"published":false`) || strings.Contains(out.String(), "Laundry")) {
					t.Fatal(out.String())
				}
				if err != nil && out.Len() != 0 {
					t.Fatal("false receipt")
				}
				return err
			}
			err := run()
			switch tc {
			case "save", "lost":
				if err != nil {
					t.Fatal(err)
				}
				h.session = uuid.New()
				if err = run(); err != nil || writes != 1 {
					t.Fatal("duplicate write", err, writes)
				}
			case "offline", "revoked", "conflict", "mismatch", "session_change":
				if err == nil || writes != 1 {
					t.Fatal(tc, writes, err)
				}
			default:
				if err == nil || writes != 0 {
					t.Fatal(tc, writes, err)
				}
			}
		})
	}
}
