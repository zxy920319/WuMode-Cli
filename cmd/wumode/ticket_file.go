package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type ticketFile struct {
	ID      uuid.UUID `json:"file_id"`
	Version uuid.UUID `json:"version_id"`
	Name    string    `json:"name"`
	SHA     string    `json:"sha256"`
	Bytes   int       `json:"bytes"`
	Refs    []struct {
		Kind   string
		Target uuid.UUID
	} `json:"refs"`
}

// Select a linked version, not the current project-wide file of the same name.
func linkedFile(call packCall, ticket remote.Response, name string) (ticketFile, error) {
	var match ticketFile
	q, _ := json.Marshal(map[string]any{"kind": "ticket", "target": ticket.Ticket, "name": name})
	for offset := 0; offset < 5000; offset += 50 {
		r, err := call("files", remote.Request{Kind: "list", Task: q, Offset: offset})
		if err != nil {
			return ticketFile{}, err
		}
		if r.Device != ticket.Device || r.Session != ticket.Session {
			return ticketFile{}, errDenied
		}
		var rows []ticketFile
		if json.Unmarshal(r.Context, &rows) != nil || rows == nil || len(rows) > 50 {
			return ticketFile{}, invalid
		}
		for _, f := range rows {
			if f.Name != name {
				continue
			}
			linked := false
			for _, ref := range f.Refs {
				if ref.Kind == "ticket" && ref.Target == *ticket.Ticket {
					linked = true
				}
			}
			if !linked || f.ID == uuid.Nil || f.Version == uuid.Nil || len(f.SHA) != 64 {
				return ticketFile{}, errDenied
			}
			if match.ID != uuid.Nil {
				return ticketFile{}, fmt.Errorf("multiple linked versions; select an exact version with files get JSON")
			}
			match = f
		}
		if len(rows) < 50 {
			if match.ID == uuid.Nil {
				return ticketFile{}, fmt.Errorf("no attachment with that exact name on this ticket")
			}
			return match, nil
		}
	}
	return ticketFile{}, fmt.Errorf("incomplete attachment list; select an exact version")
}

func getTicketFile(project, device uuid.UUID, call packCall, args []string, out io.Writer) error {
	if len(args) != 5 || args[0] != "get" || !ticketKeyPattern.MatchString(args[1]) || args[3] != "--out" {
		return invalid
	}
	key, name, dest := strings.ToUpper(args[1]), args[2], args[4]
	if name == "" || len(name) > 255 || strings.ContainsAny(name, "/\\:\x00\r\n") || !filepath.IsLocal(dest) || strings.ContainsAny(dest, ":\x00\r\n") {
		return invalid
	}
	ticket, err := call("context", remote.Request{TicketKey: key})
	if err != nil {
		return err
	}
	var v packView
	if ticket.Device == uuid.Nil || ticket.Session == uuid.Nil || device != uuid.Nil && ticket.Device != device || ticket.TicketKey != key ||
		ticket.Ticket == nil || *ticket.Ticket == uuid.Nil || json.Unmarshal(ticket.Context, &v) != nil || v.Ticket.Project != project || v.Ticket.ID != *ticket.Ticket {
		return errDenied
	}
	f, err := linkedFile(call, ticket, name)
	if err != nil {
		return err
	}
	q, _ := json.Marshal(map[string]any{"version_id": f.Version})
	r, err := call("files", remote.Request{Kind: "get", Object: f.ID, Task: q})
	if err != nil {
		return err
	}
	var got struct {
		ticketFile
		Data []byte `json:"data"`
	}
	if r.Device != ticket.Device || r.Session != ticket.Session || json.Unmarshal(r.Context, &got) != nil || got.ID != f.ID || got.Version != f.Version || got.Name != name ||
		got.SHA != f.SHA || got.Data == nil || len(got.Data) != f.Bytes || fmt.Sprintf("%x", sha256.Sum256(got.Data)) != f.SHA {
		return fmt.Errorf("attachment identity or content mismatch; nothing saved")
	}
	// The caller chooses a new local file. Never follow a server-supplied path.
	root, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(got.Data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = root.Remove(dest)
		return fmt.Errorf("attachment write failed; verify destination")
	}
	return json.NewEncoder(out).Encode(summaryFields{"saved": dest, "bytes": len(got.Data), "sha256": got.SHA})
}
