package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Re-enter the actual CLI in a fresh process for each invocation. Only the
// protected device slots and the isolated HTTPS fixture survive between runs.
func TestAccessReuseProcess(t *testing.T) {
	if os.Getenv("WUMODE_TEST_REUSE_CHILD") == "1" {
		if len(os.Args) < 4 || os.Args[2] != "--" {
			t.Fatal("missing child arguments")
		}
		os.Args = append([]string{os.Args[0]}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	workspace, device, actor := uuid.New(), uuid.New(), uuid.New()
	projects := []uuid.UUID{uuid.New(), uuid.New()}
	chats := []string{uuid.NewString(), uuid.NewString()}
	sessions := map[string]uuid.UUID{chats[0]: uuid.New(), chats[1]: uuid.New()}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in remote.Request
		if json.NewDecoder(r.Body).Decode(&in) != nil || sessions[in.Native] == uuid.Nil || r.Header.Get("Authorization") != "Bearer "+in.Project.String() {
			t.Error("unexpected registration or session")
			w.WriteHeader(403)
			return
		}
		w.Header().Set("WuMode-Version", remote.Version)
		c := map[string]any{"project_id": in.Project, "workspace_id": workspace}
		switch r.URL.Path {
		case remote.Prefix + "status":
			c["capabilities_version"] = 1
			c["business_access"] = true
			c["access_pending"] = false
			c["unified_device"] = true
		case remote.Prefix + "manage":
			if in.Kind != "capabilities" {
				t.Error("unexpected mutation")
				w.WriteHeader(403)
				return
			}
			c["actor_id"] = actor
			c["protocol_version"] = 1
			c["operations"] = map[string]any{"board.overview": map[string]string{"status": "available", "target": "project", "entry": "overview"}}
		default:
			t.Error("unexpected pairing or action")
			w.WriteHeader(404)
			return
		}
		ctx, _ := json.Marshal(c)
		json.NewEncoder(w).Encode(remote.Response{Session: sessions[in.Native], Device: device, Context: ctx})
	}))
	defer srv.Close()
	for _, id := range projects {
		slot := productJoin(deviceDir(dir, device), "projects", id.String())
		if err := save(writeDevicePath(slot), profile{Origin: srv.URL, Project: id, Token: id.String(), Roots: initTestCert(t, srv)}); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, chat := range chats {
		for _, id := range projects {
			for _, action := range []string{"status", "capabilities"} {
				cmd := exec.Command(exe, "-test.run=^TestAccessReuseProcess$", "--", "--session", chat, "--device", device.String(), "--project", id.String(), action)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "WUMODE_TEST_REUSE_CHILD=1")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v %s", action, err, out)
				}
				var result map[string]any
				if json.Unmarshal(out, &result) != nil || result["device_id"] != device.String() || result["session_id"] != sessions[chat].String() {
					t.Fatalf("invalid identity or stdout: %s", out)
				}
				c := result["context"].(map[string]any)
				if c["project_id"] != id.String() || c["workspace_id"] != workspace.String() {
					t.Fatal("wrong project or workspace")
				}
				if action == "status" {
					if c["business_access"] != true || c["access_pending"] != false || result["native_id"] != chat || result["authorization"] != "authorized" {
						t.Fatal("status JSON contract changed")
					}
				} else if c["actor_id"] != actor.String() || len(result) != 3 || c["operations"] == nil {
					t.Fatal("capability JSON contract changed")
				}
			}
		}
	}
}

func TestAccessReusesOnlyVerifiedSlot(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	p := profile{Origin: "https://hub.example", Project: project, Token: "fixture"}
	if err := save(writeDevicePath(dir), p); err != nil {
		t.Fatal(err)
	}
	slot := deviceDir(dir, device)
	if err := save(writeDevicePath(slot), p); err != nil {
		t.Fatal(err)
	}
	route := projectAccess{Origin: p.Origin, Project: project, Device: device, Explicit: true, slot: slot}
	if _, err := profileFor(native, route); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(writeDevicePath(slot)); err != nil {
		t.Fatal(err)
	}
	if _, err := profileFor(native, route); err == nil {
		t.Fatal("switched to another slot")
	}
}

func TestInitPendingOrInactiveNeverPairs(t *testing.T) {
	for _, tc := range []struct{ name, want, next string }{
		{"legacy", "access_pending", "check pending access"},
		{"business", "access_pending", "sync-access"},
		{"inactive", "denied", "Access management"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, native := t.TempDir(), uuid.NewString()
			project, device, workspace, session := uuid.New(), uuid.New(), uuid.New(), uuid.New()
			p := capabilitiesFixture(t, project, native, func(w http.ResponseWriter, action string) {
				if action != "status" {
					t.Error("unexpected action " + action)
				}
				if tc.name == "inactive" {
					w.WriteHeader(401)
					json.NewEncoder(w).Encode(map[string]string{"machine_code": "credential_inactive"})
					return
				}
				raw, _ := json.Marshal(map[string]any{"project_id": project, "workspace_id": workspace, "business_access": tc.name == "business", "access_pending": true, "unified_device": true})
				json.NewEncoder(w).Encode(remote.Response{Session: session, Device: device, Context: raw})
			})
			p.Native = ""
			if err := save(writeDevicePath(dir), p); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			err := initCommand(dir, native, t.TempDir(), uuid.Nil, project, nil, &out)
			var result initResult
			if err == nil || json.Unmarshal(out.Bytes(), &result) != nil || result.Status != tc.want || !strings.Contains(result.Next, tc.next) || strings.Contains(result.Next, "wumode connect") {
				t.Fatalf("unexpected recovery %v: %s", err, &out)
			}
		})
	}
}
