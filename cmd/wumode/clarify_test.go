package main

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"strings"
	"testing"
)

func TestClarify(t *testing.T) {
	for _, tc := range []string{"available", "answered", "conflict", "denied", "unsupported", "404", "409", "offline", "revoked", "foreign", "private", "complete", "read_first"} {
		t.Run(tc, func(t *testing.T) {
			w := readerIdentity{Draft: "available", Patch: "available", Project: uuid.New(), Device: uuid.New(), Session: uuid.New()}
			g := summaryFields{"status": "available", "rules": []summaryFields{}}
			b := briefResult{Verified: summaryFields{"guidance": g}}
			d := draftView{Project: w.Project, Items: map[string]draftAnswer{}, Locked: []string{}}
			want, status, reads := "check_impact", "available", 1
			switch tc {
			case "denied", "unsupported":
				w.Draft = tc
				want, status, reads = "review_sources", tc, 0
			case "404":
				want, status = "review_sources", "not_found"
			case "409":
				want, status = "review_sources", "conflict"
			case "offline":
				want, status = "review_sources", "unavailable"
			case "revoked":
				want, status = "review_sources", "denied"
			case "conflict":
				g["status"] = "conflict"
				want = "needs_input"
			case "read_first":
				g["review_sources"] = []int{0}
				want = "review_sources"
			case "foreign":
				d.Project = uuid.New()
			case "answered", "private", "complete":
				d.Version = 2
				d.Items["boundary"] = draftAnswer{"Laundry only", "accept", "manual"}
				d.Items["tradeoff"] = draftAnswer{"", "defer", "manual"}
				d.Items["outcome"] = draftAnswer{"", "ignore", "manual"}
				d.Locked = []string{"review"}
				if tc == "private" {
					d.Items["boundary"] = draftAnswer{"Bearer sensitive-value", "accept", "manual"}
				}
				if tc == "complete" {
					d.Locked = draftKeys[3:]
					want = "continue"
				}
			}
			err := b.clarify(w, func(a string, q remote.Request) (remote.Response, error) {
				reads--
				if a != "manage" || q.Kind != "foundation_draft" || q.Key != uuid.Nil {
					t.Fatal(q)
				}
				r := remote.Response{Device: w.Device, Session: w.Session, Context: wireJSON(d)}
				switch tc {
				case "offline":
					return r, errors.New("network")
				case "404":
					return r, coreHTTPError(404)
				case "409":
					return r, coreHTTPError(409)
				case "revoked":
					return r, coreHTTPError(403)
				}
				return r, nil
			})
			if tc == "foreign" {
				if err == nil {
					t.Fatal("wrong project")
				}
				return
			}
			p := b.Verified["clarification"].(summaryFields)
			raw, _ := json.Marshal(b)
			if reads != 0 || err != nil || p["action"] != want || p["draft_status"] != status || strings.Contains(string(raw), "sensitive-value") {
				t.Fatal(string(raw), err)
			}
			if tc == "answered" && p["candidate"] != "audience" {
				t.Fatal(p)
			}
		})
	}
}
