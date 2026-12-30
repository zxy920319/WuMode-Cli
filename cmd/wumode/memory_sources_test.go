package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestMemorySources(t *testing.T) {
	actor, workspace, device, pinned := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []string{"enabled", "other_project", "off", "not_visible", "denied", "offline", "lag", "wrong_index", "changed_head", "wrong_session", "conflict", "old_hub"} {
		t.Run(tc, func(t *testing.T) {
			p := profile{Project: uuid.New(), Native: device.String()}
			status := remote.Response{Device: device, Session: uuid.New(), Context: wireJSON(map[string]any{"project_id": p.Project, "workspace_id": workspace})}
			commit := strings.Repeat("a", 40)
			if tc == "other_project" {
				commit = strings.Repeat("b", 40)
			}
			reads, heads := 0, 0
			call := func(action string, in remote.Request) (remote.Response, error) {
				r := status
				if action != "manage" || in.Key != uuid.Nil {
					t.Fatal("unexpected write")
				}
				switch in.Kind {
				case "capabilities":
					ops := map[string]capabilityOperation{}
					for k, v := range map[string]string{"memory.capabilities": "manage memory_read capabilities", "memory.personal.capabilities": "memory work personal capabilities", "memory.personal.preferences": "memory work personal preferences", "memory.local-charter": "memory local-charter", "projects.foundations": "manage foundations"} {
						target := "project"
						if strings.Contains(k, "personal") {
							target = "workspace"
						}
						if tc == "old_hub" && k == "projects.foundations" {
							continue
						}
						ops[k] = capabilityOperation{Status: "available", Entry: v, Target: target}
					}
					r.Context = wireJSON(capabilityCatalog{Protocol: 1, Workspace: workspace, Project: p.Project, Actor: actor, Operations: ops})
				case "foundations":
					state := "available"
					if tc == "conflict" {
						state = "conflict"
					}
					r.Context = wireJSON(map[string]any{"project_id": p.Project, "version": 1, "status": state, "sources": []any{map[string]any{"kind": "charter.local", "adoption": 1, "source_project": p.Project, "document_id": pinned, "revision": 3, "guide": "sensitive"}}})
				case "memory_read":
					if tc == "wrong_session" {
						r.Session = uuid.New()
					}
					var cmd struct{ Action, Scope string }
					if json.Unmarshal(in.Task, &cmd) != nil || cmd.Action != "capabilities" {
						t.Fatal("requested private content")
					}
					if cmd.Scope == "personal" {
						r.Context = wireJSON(map[string]any{"Personal": true, "Body": "sensitive", "Settings": map[string]any{"Mode": "candidate", "Preferences": tc != "off" && tc != "other_project"}})
					} else {
						heads++
						head := commit
						if tc == "changed_head" && heads > 1 {
							head = strings.Repeat("c", 40)
						}
						r.Context = wireJSON(map[string]any{"LocalGit": true, "Head": head})
					}
				default:
					t.Fatal("unexpected call", in.Kind)
				}
				return r, nil
			}
			fetch := func(path string, data []byte) ([]byte, error) {
				reads++
				if path == "search" {
					if !bytes.Contains(data, []byte(p.Project.String())) {
						t.Fatal("project missing")
					}
					switch tc {
					case "offline":
						return nil, memoryDown
					case "lag":
						return nil, memoryLag
					case "wrong_index":
						return wireJSON(map[string]string{"snapshot": "s", "commit": "stale"}), nil
					}
					return wireJSON(map[string]string{"snapshot": "s", "commit": commit}), nil
				}
				if tc == "denied" {
					return nil, memoryDenied
				}
				if tc == "not_visible" {
					return nil, memoryMissing
				}
				return wireJSON(map[string]any{"snapshot": "s", "commit": commit, "markdown": "sensitive", "document_id": charterID, "origin": map[string]string{"space_id": charterSpace, "scope": "space"}}), nil
			}
			var out bytes.Buffer
			err := p.memorySources(status, call, fetch, &out)
			if tc == "denied" || tc == "wrong_session" {
				if !errors.Is(err, memoryDenied) || out.Len() != 0 || reads > 2 {
					t.Fatal(err, out.String(), reads)
				}
				return
			}
			var m memoryOrigins
			if err != nil || json.Unmarshal(out.Bytes(), &m) != nil || m.Project != p.Project || strings.Contains(out.String(), "sensitive") {
				t.Fatal(err, out.String())
			}
			expected := map[string]string{"offline": "unavailable", "lag": "index_changed", "wrong_index": "index_changed", "changed_head": "index_changed", "not_visible": "not_visible"}[tc]
			if expected == "" {
				expected = "verified"
			}
			if m.Shared != expected || (expected == "verified" && m.Commit != commit) || (expected != "verified" && m.Commit != "") {
				t.Fatal(m)
			}
			if tc == "old_hub" {
				if m.Rules != "unknown" {
					t.Fatal(m)
				}
			} else if len(m.Pinned) != 1 || m.Pinned[0].Revision != 3 || m.Pinned[0].ID != pinned {
				t.Fatal(m)
			}
			if tc == "conflict" && !strings.Contains(m.Next, "conflicting") {
				t.Fatal(m)
			}
			if (tc == "off" || tc == "other_project") != (m.Personal == "off") {
				t.Fatal(m)
			}
		})
	}
}
