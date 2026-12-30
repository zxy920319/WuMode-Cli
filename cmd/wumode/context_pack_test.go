package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type syntheticHub struct {
	project, workspace, device, session, actor uuid.UUID
	reply                                      remote.Response
	calls                                      []string
	reads, pages                               int
	failure                                    string
}

func fixtureHub(t *testing.T) *syntheticHub {
	t.Helper()
	h := &syntheticHub{project: uuid.MustParse("00000000-0000-4000-8000-000000000001"), workspace: uuid.New(), device: uuid.New(), session: uuid.New(), actor: uuid.New()}
	raw, err := os.ReadFile("../../internal/core/contextpack/testdata/cli-ticket.json")
	if err != nil || json.Unmarshal(raw, &h.reply) != nil {
		t.Fatal("wire sample unavailable", err)
	}
	return h
}
func (h *syntheticHub) call(action string, q remote.Request) (remote.Response, error) {
	r := remote.Response{Device: h.device, Session: h.session}
	h.calls = append(h.calls, action+"/"+q.Kind)
	switch action + "/" + q.Kind {
	case "status/":
		if h.failure == "offline" {
			return r, errOffline
		}
		if h.failure == "revoke" && h.reads > 0 {
			return r, coreHTTPError(403)
		}
		version := 1
		if h.failure == "legacy" {
			version = 0
		}
		r.Context = wireJSON(map[string]any{"project_id": h.project, "workspace_id": h.workspace, "expires_at": "9999-12-31T00:00:00Z", "project_scopes": map[string]bool{"read": true}, "capabilities_version": version, "context_facts_v1": h.failure != "missing-facts"})
	case "manage/capabilities":
		r.Context = wireJSON(capabilityCatalog{Protocol: 1, Workspace: h.workspace, Project: h.project, Actor: h.actor, Operations: map[string]capabilityOperation{"board.context-facts": {Status: "available", Entry: "context-facts", Target: "project"}, "board.evidence": {Status: "available", Entry: "evidence", Target: "project"}, "board.context": {Status: "available", Entry: "context", Target: "project"}}})
	case "context-facts/":
		return r, coreHTTPError(503)
	case "context/":
		h.reads++
		if q.Ticket == uuid.Nil && (q.TicketKey != "OLD-17" || h.reads > 1) || q.Ticket != uuid.Nil && q.Ticket != *h.reply.Ticket {
			panic("unbound read")
		}
		r = h.reply
		r.Device = h.device
		r.Session = h.session
		if h.failure == "device" {
			r.Device = uuid.New()
		}
		if h.reads%2 == 0 && (h.failure == "drift" || h.failure == "once" && h.reads == 2) {
			r.Version++
		}
		if h.failure == "cross" {
			r.Context = bytes.ReplaceAll(r.Context, []byte(h.project.String()), []byte(uuid.NewString()))
		}
		if h.failure == "retarget" && h.reads == 2 {
			other := uuid.New()
			r.Ticket = &other
		}
	case "context/publication":
		if q.Ticket != *h.reply.Ticket || q.Snapshot != *h.reply.Snapshot || q.Object != h.project {
			panic("unbound page")
		}
		h.pages++
		if h.failure == "forbidden" {
			return r, coreHTTPError(403)
		}
		if h.failure == "gone" {
			return r, coreHTTPError(404)
		}
		r.Ticket = h.reply.Ticket
		r.Snapshot = h.reply.Snapshot
		if h.failure == "snapshot" {
			id := uuid.New()
			r.Snapshot = &id
		}
		chars := []rune(pageText())
		end := min(q.Offset+16384, len(chars))
		var next any
		if end < len(chars) {
			next = end
		}
		if h.failure == "repeat" {
			next = q.Offset
		}
		body := string(chars[q.Offset:end])
		if h.failure == "hash" && h.pages == 2 {
			body = strings.Replace(body, "🐋", "🦊", 1)
		}
		r.Context = wireJSON(map[string]any{"offset": q.Offset, "id": q.Object, "revision": 1, "sha256": pageDigest(), "body": body, "next": next})
	default:
		panic("write or unknown request")
	}
	return r, nil
}
func pageText() string   { return strings.Repeat("🐋测", 16385) }
func pageDigest() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(pageText()))) }
func (h *syntheticHub) paged() {
	var doc map[string]any
	json.Unmarshal(h.reply.Context, &doc)
	doc["instruction"] = map[string]any{"id": h.project, "revision": 1, "body_bytes": len(pageText()), "sha256": pageDigest()}
	h.reply.Context = wireJSON(doc)
}
func (h *syntheticHub) preview() (pack.Result, error) {
	h.reads = 0
	return readPack(packRequest{Key: "OLD-17", Mode: "preview"}, h.project, projectAccess{}, h.call)
}
func TestPackA01A17(t *testing.T) {
	h := fixtureHub(t)
	r, err := h.preview()
	if err != nil || r.Status != "partial" || len(r.Sources) == 0 || !slices.Equal(h.calls, []string{"status/", "manage/capabilities", "context/", "context-facts/", "context/", "status/", "manage/capabilities"}) {
		t.Fatal(h.calls, err)
	}
	for _, part := range []string{"OLD-17", "AC-1", "AC-2", "无已验证进展", "完整要求"} {
		if !strings.Contains(r.Payload.(string), part) {
			t.Fatal(part)
		}
	}
	h2 := fixtureHub(t)
	byID, err := readPack(packRequest{ID: h2.reply.Ticket.String(), Mode: "preview"}, h2.project, projectAccess{}, h2.call)
	if err != nil || byID.ContentID != r.ContentID {
		t.Fatal("key and UUID differ", err)
	}
	for _, scenario := range []string{"device", "cross", "retarget", "revoke", "offline", "legacy", "drift", "once"} {
		t.Run(scenario, func(t *testing.T) {
			h := fixtureHub(t)
			h.failure = scenario
			got, err := h.preview()
			if scenario == "once" {
				if err != nil || h.reads != 4 || got.ContentID != r.ContentID {
					t.Fatal(err, h.reads)
				}
				return
			}
			want := map[string]string{"offline": "source_unavailable", "legacy": "unsupported_version", "drift": "source_changed"}[scenario]
			if want == "" {
				want = "access_denied"
			}
			if err == nil || packFailure(err).Code != want || got.Payload != nil {
				t.Fatal(scenario, err)
			}
			if scenario == "legacy" && len(h.calls) != 1 || scenario == "drift" && h.reads != 4 {
				t.Fatal(h.calls)
			}
		})
	}
}
func TestPackA02A03(t *testing.T) {
	for failure, code := range map[string]string{"": "", "repeat": "publication_invalid", "snapshot": "source_changed", "hash": "publication_invalid", "forbidden": "access_denied", "gone": "required_unavailable"} {
		t.Run("pages_"+failure, func(t *testing.T) {
			h := fixtureHub(t)
			h.paged()
			h.failure = failure
			r, err := h.preview()
			if code == "" {
				if err != nil || h.pages != 3 || strings.Contains(r.Payload.(string), "🐋") {
					t.Fatal(h.calls, err)
				}
			} else if err == nil || packFailure(err).Code != code || r.Payload != nil {
				t.Fatal(h.calls, err)
			}
		})
	}
}
func TestPackA04(t *testing.T) {
	h := fixtureHub(t)
	r, err := h.preview()
	if err != nil || len(r.Missing) != 1 || r.Missing[0].Kind != "facts" {
		t.Fatal(r.Missing, err)
	}
	var raw map[string]any
	json.Unmarshal(h.reply.Context, &raw)
	ticket := raw["ticket"].(map[string]any)
	def := ticket["definition"].(map[string]any)
	def["spec_ids"] = []uuid.UUID{uuid.New()}
	h.reply.Context = wireJSON(raw)
	r, err = h.preview()
	if err != nil || !slices.Contains(r.Missing, pack.Gap{Kind: "spec", Reason: "missing_reference"}) {
		t.Fatal(err, r.Missing)
	}
	delete(raw, "specs")
	h.reply.Context = wireJSON(raw)
	r, err = h.preview()
	if err != nil || !slices.Contains(r.Missing, pack.Gap{Kind: "specs", Reason: "not_returned"}) {
		t.Fatal(err, r.Missing)
	}
	h.paged()
	h.failure = "forbidden"
	if got, err := h.preview(); err == nil || got.Payload != nil {
		t.Fatal("disclosed revoked material")
	}
}
func TestPackLimits(t *testing.T) {
	h := fixtureHub(t)
	h.paged()
	r, err := readPack(packRequest{Mode: "pointer", Key: "OLD-17"}, h.project, projectAccess{}, h.call)
	if err != nil || h.pages != 0 || strings.Contains(string(wireJSON(r)), "AC-1") {
		t.Fatal(err, r)
	}
	h = fixtureHub(t)
	if r, err = readPack(packRequest{Mode: "full", Key: "OLD-17"}, h.project, projectAccess{}, h.call); err == nil || r.Payload != nil {
		t.Fatal("unexpected full")
	}
	for _, bad := range []string{`{}`, `{"ticket_key":"OLD-17","ticket_key":"OLD-18"}`, `{"ticket_key":"OLD-17","grant":true}`, `{"ticket_key":"OLD-17","ticket_id":""}`, `{"ticket_key":"OLD-17","topics":["https://invalid"]}`, `{"ticket_key":"OLD-17","mode":null}`, `{"ticket_key":"OLD-17"}{}`, strings.Repeat(" ", 16384) + `{"ticket_key":"OLD-17"}`} {
		if _, err := parsePackRequest(strings.NewReader(bad)); err == nil {
			t.Fatal("bad request accepted")
		}
	}
}

func TestPackProjectionGaps(t *testing.T) {
	h := fixtureHub(t)
	h.reply.LatestProgress = "Bearer PRIVATE_CANARY\nC:\\Sensitive Folder\\PRIVATE_CANARY\nstatus pending"
	r, err := h.preview()
	if err != nil || strings.Contains(string(wireJSON(r)), "PRIVATE_CANARY") || strings.Contains(r.Payload.(string), "status pending") {
		t.Fatal("unsafe report", err)
	}
	for _, request := range []string{`{"ticket_key":"OLD-17","format":"json"}`, `{"ticket_key":"OLD-17","mode":"pointer"}`} {
		req, err := parsePackRequest(strings.NewReader(request))
		if err != nil {
			t.Fatal(err)
		}
		h = fixtureHub(t)
		r, err = readPack(req, h.project, projectAccess{}, h.call)
		var out bytes.Buffer
		exit := writePack(&out, r, err)
		if !json.Valid(out.Bytes()) || req.Mode == "pointer" && exit != nil || req.Mode == "preview" && exit != packExit(7) {
			t.Fatal(request, exit)
		}
	}
}
