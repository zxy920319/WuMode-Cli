package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestAttachmentStaysOutOfOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	project, tid, fid, vid := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ticket := remote.Response{Device: uuid.New(), Session: uuid.New(), Ticket: &tid, TicketKey: "WI-007",
		Context: wireJSON(summaryFields{"ticket": summaryFields{"project_id": project, "id": tid}})}
	content := []byte("private file")
	digest := fmt.Sprintf("%x", sha256.Sum256(content))
	for _, mode := range []string{"ok", "exists", "denied", "digest", "mismatch", "unlinked", "duplicate", "offline", "outside", "session"} {
		t.Run(mode, func(t *testing.T) {
			dest := mode + ".bin"
			if mode == "outside" {
				dest = "../bad"
			}
			if mode == "exists" {
				if err := os.WriteFile(dest, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			call := func(action string, q remote.Request) (remote.Response, error) {
				if mode == "outside" {
					t.Fatal("invalid destination still fetched")
				}
				if action == "context" && q.TicketKey == ticket.TicketKey {
					return ticket, nil
				}
				if action != "files" || q.Key != uuid.Nil {
					t.Fatal(action)
				}
				r := remote.Response{Device: ticket.Device, Session: ticket.Session}
				switch q.Kind {
				case "list":
					if !bytes.Contains(q.Task, []byte(tid.String())) {
						t.Fatal("unscoped list")
					}
					item := summaryFields{"file_id": fid, "version_id": vid, "name": "shot.png", "bytes": len(content), "sha256": digest, "refs": []any{summaryFields{"kind": "ticket", "target": tid}}}
					if mode == "unlinked" {
						delete(item, "refs")
					}
					rows := []any{item}
					if mode == "duplicate" {
						rows = append(rows, item)
					}
					r.Context = wireJSON(rows)
				case "get":
					if mode == "duplicate" || mode == "unlinked" || q.Object != fid || !bytes.Contains(q.Task, []byte(vid.String())) {
						t.Fatal("wrong version fetched")
					}
					if mode == "denied" {
						return r, coreHTTPError(403)
					}
					if mode == "offline" {
						return r, errOffline
					}
					if mode == "session" {
						r.Session = uuid.New()
					}
					body := summaryFields{"file_id": fid, "version_id": vid, "name": "shot.png", "data": content, "sha256": digest}
					if mode == "mismatch" {
						body["version_id"] = uuid.New()
					}
					if mode == "digest" {
						body["data"] = []byte("changed file")
					}
					r.Context = wireJSON(body)
				default:
					t.Fatal(q.Kind)
				}
				return r, nil
			}
			err := getTicketFile(project, ticket.Device, call, []string{"get", "WI-007", "shot.png", "--out", dest}, &out)
			if strings.Contains(out.String(), "cHJpdmF0ZSBmaWxl") || bytes.Contains(out.Bytes(), content) {
				t.Fatal("body leaked")
			}
			if mode == "outside" {
				if err == nil {
					t.Fatal("outside workspace")
				}
				return
			}
			got, readErr := os.ReadFile(dest)
			if mode == "ok" {
				if err != nil || readErr != nil || !bytes.Equal(got, content) || !strings.Contains(out.String(), digest) {
					t.Fatal(err, readErr, out.String())
				}
			} else if err == nil || out.Len() > 0 || mode == "exists" && string(got) != "keep" || mode != "exists" && !os.IsNotExist(readErr) {
				t.Fatal(err, readErr, out.String())
			}
		})
	}
}
