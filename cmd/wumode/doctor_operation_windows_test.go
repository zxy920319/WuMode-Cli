package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestDoctorOperationLocal(t *testing.T) {
	home := t.TempDir()
	target := doctorTarget{home: home, native: uuid.NewString()}
	var b bytes.Buffer
	if run([]string{"doctor", "operations"}, home, target.native, nil, &b) != nil || !strings.Contains(b.String(), "memory.local-charter") {
		t.Fatal(b.String())
	}
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "hooks.json"), []byte(`{"hooks":{"SessionStart":[{"command":"secret hook session-start --harness codex"}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	o := target.probe("hook")
	if o.State != "unknown" || o.Reason != "no_event_receipt" || len(o.Evidence) != 1 {
		t.Fatal(o)
	}
	o.deckObservation(deckStatus{Installation: "not_installed"})
	if o.State != "not_applicable" {
		t.Fatal(o)
	}
	if target.probe("skills").State != "attention" {
		t.Fatal("missing skills")
	}
	if target.probe("status").State != "blocked" {
		t.Fatal("guessed project")
	}
}

func TestDoctorOperationMemory(t *testing.T) {
	for _, mode := range []string{"ok", "404", "denied", "lag", "old", "moved", "revoked", "moved404"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			project, device, session, workspace, actor := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
			native := uuid.NewString()
			pub, priv, _ := ed25519.GenerateKey(rand.Reader)
			grant := uuid.New()
			moved := mode == "moved" || mode == "revoked" || mode == "moved404"
			head := strings.Repeat("a", 40)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				setVersionHeader(w.Header(), remote.Version)
				enc := json.NewEncoder(w)
				res := func(v any) {
					raw, _ := json.Marshal(v)
					enc.Encode(remote.Response{Session: session, Device: device, Context: raw})
				}
				switch path := r.URL.Path; path {
				case remote.Prefix + "origin-proof":
					var q struct{ Challenge []byte }
					if r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&q) != nil {
						t.Error("probe")
					}
					enc.Encode(map[string]any{"signature": ed25519.Sign(priv, append([]byte("wumode/origin/v1\x00https://"+r.Host+"\x00"), q.Challenge...))})
				case remote.Prefix + "status", remote.Prefix + "manage":
					var q remote.Request
					if json.NewDecoder(r.Body).Decode(&q) != nil || q.Project != project || q.Native != native || r.Header.Get("Authorization") != "Bearer secret-hub" {
						t.Error("wrong route")
						w.WriteHeader(403)
						return
					}
					if path == remote.Prefix+"status" {
						version := 1
						if mode == "old" {
							version = 0
						}
						res(map[string]any{"instance_key": pub, "grant_id": grant, "workspace_id": workspace, "project_id": project, "project_scopes": map[string]bool{"read": true}, "memory_read": true, "unified_device": true, "expires_at": time.Now().Add(time.Hour), "capabilities_version": version, "build": "other-commit"})
						return
					}
					switch q.Kind {
					case "capabilities":
						res(capabilityCatalog{1, workspace, project, actor, map[string]capabilityOperation{"memory.local-charter": {Entry: "memory local-charter", Target: "project", Status: "available"}}})
					case "memory_read":
						if string(q.Task) != `{"Action":"capabilities"}` {
							t.Error("unexpected request")
						}
						res(map[string]any{"Head": head, "LocalGit": true})
					default:
						t.Error("write or unknown request")
						w.WriteHeader(403)
					}
				case remote.Prefix + "memory-check":
					if mode == "revoked" {
						w.WriteHeader(403)
						return
					}
					enc.Encode(map[string]string{"scope": "memory:read"})
				case "/api/memory/v1/search":
					sha := head
					if mode == "lag" {
						sha = strings.Repeat("b", 40)
					}
					enc.Encode(map[string]string{"commit": sha, "snapshot": "s"})
				case "/api/memory/v1/documents/" + charterID, "/api/memory/v1/documents/" + legacyCharterID:
					if r.Method != "GET" || r.URL.Query().Get("project_id") != project.String() || r.Header.Get("Authorization") != "Bearer secret-product" {
						t.Error("document route")
					}
					switch mode {
					case "404", "moved404":
						http.Error(w, "secret-body", 404)
					case "denied":
						if strings.HasSuffix(path, legacyCharterID) {
							t.Error("retried denial")
						}
						w.WriteHeader(403)
					case "ok", "moved":
						enc.Encode(map[string]any{"origin": map[string]string{"scope": "space", "space_id": "wumode"}, "commit": head, "document_id": charterID, "snapshot": "s", "markdown": "secret-body"})
					default:
						t.Error("unexpected document request")
						w.WriteHeader(403)
					}
				default:
					t.Error("unexpected request", path)
					w.WriteHeader(403)
				}
			}))
			defer server.Close()
			p := profile{Project: project, Token: "secret-hub", Origin: server.URL, Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
			if moved {
				p.PreviousOrigin = "https://retired.invalid"
				p.Anchor = &hubAnchor{pub, workspace, project, grant, device}
			}
			if save(writeDevicePath(root), p) != nil {
				t.Fatal("hub")
			}
			if moved {
				p.Origin = p.PreviousOrigin
				p.Anchor = nil
				p.PreviousOrigin = ""
			}
			p.Native = device.String()
			p.Token = "secret-product"
			if save(writeJoin(root, "products", "memory", project.String()+".dpapi"), p) != nil {
				t.Fatal("memory")
			}
			var out bytes.Buffer
			if moved {
				if err := run([]string{"--project", project.String(), "doctor", "repair", "--for", "memory.local-charter"}, root, native, nil, &out); err != nil {
					t.Fatal(err)
				}
				var result repairRun
				if json.Unmarshal(out.Bytes(), &result) != nil || len(result.Items) != 1 || strings.Contains(out.String(), "secret") || strings.Contains(out.String(), server.URL) {
					t.Fatal("unsafe report")
				}
				item := result.Items[0]
				if item.State != map[string]string{"moved": "verified", "moved404": "failed", "revoked": "authorization_required"}[mode] {
					t.Fatalf("%+v", item)
				}
				saved, _ := load(writeJoin(root, "products", "memory", project.String()+".dpapi"))
				if (mode == "moved") != (saved.Origin == server.URL) || mode == "moved404" && item.Rollback != "restored" {
					t.Fatal(item)
				}
				return
			}
			if err := run([]string{"--project", project.String(), "doctor", "--for", "memory.local-charter", "--json"}, root, native, nil, &out); err != nil {
				t.Fatal(err)
			}
			var o doctorObservation
			if json.Unmarshal(out.Bytes(), &o) != nil || strings.Contains(out.String(), "secret") || strings.Contains(out.String(), native) || o.Condition == "" || o.Alternative == "" || o.Observed == 0 || o.Scope.Device != device {
				t.Fatal(out.String())
			}
			want := map[string]string{"ok": "ready", "404": "failed", "denied": "blocked", "lag": "blocked", "old": "unknown"}[mode]
			if o.State != want || mode == "404" && !strings.Contains(out.String(), "memory.status:read") {
				t.Fatal(o)
			}
		})
	}
}
