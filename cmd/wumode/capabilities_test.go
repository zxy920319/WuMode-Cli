package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// Exercise the same TLS transport, remote envelope and profile binding as the CLI.
func capabilitiesFixture(t *testing.T, project uuid.UUID, native string, handler func(http.ResponseWriter, string)) profile {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in remote.Request
		action := strings.TrimPrefix(r.URL.Path, remote.Prefix)
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Project != project || in.Native != native || in.Key != uuid.Nil || r.Header.Get("Authorization") != "Bearer fixture-secret" || (action == "manage") != (in.Kind == "capabilities") {
			t.Error("wrong target, credential or request")
		}
		w.Header().Set("WuMode-Version", remote.Version)
		handler(w, action)
	}))
	t.Cleanup(server.Close)
	return profile{Origin: server.URL, Project: project, Native: native, Token: "fixture-secret", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
}

func TestCapabilitiesFailures(t *testing.T) {
	project, workspace, device, session := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		name, action string
		code         int
		want         string
	}{
		{"unknown", "status", 401, "unauthorized"},
		{"inactive", "status", 401, "credential_inactive"},
		{"revoked_between_reads", "manage", 401, "credential_inactive"},
		{"no_grant", "status", 403, "unauthorized"},
		{"denied", "manage", 403, "unauthorized"},
		{"wrong_project", "status", 404, "target_mismatch"},
		{"offline", "status", 0, "offline"},
		{"busy", "manage", 503, "unavailable"},
		{"version", "status", 426, "unsupported"},
		{"old", "status", 200, "unsupported"},
		{"wrong_device", "status", 200, "target_mismatch"},
		{"changed_workspace", "manage", 200, "target_mismatch"},
		{"changed_project", "manage", 200, "target_mismatch"},
		{"changed_session", "manage", 200, "target_mismatch"},
		{"new_protocol", "manage", 200, "unsupported"},
		{"invalid_entry", "manage", 200, "invalid_response"},
		{"missing_actor", "manage", 200, "invalid_response"},
		{"unknown_status", "manage", 200, "invalid_response"},
		{"missing_reason", "manage", 200, "invalid_response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := capabilitiesFixture(t, project, uuid.NewString(), func(w http.ResponseWriter, action string) {
				if action != "status" && action != tc.action {
					t.Errorf("unexpected follow-up %s", action)
				}
				r := remote.Response{Device: device, Session: session}
				c := map[string]any{"project_id": project, "workspace_id": workspace, "capabilities_version": 1, "private": "secret"}
				if action == tc.action {
					if tc.code != 200 {
						w.WriteHeader(tc.code)
						code := "unauthorized"
						if tc.name == "inactive" || tc.name == "revoked_between_reads" {
							code = "credential_inactive"
						}
						json.NewEncoder(w).Encode(map[string]any{"machine_code": code, "private": "secret"})
						return
					}
					op := map[string]string{"status": "available", "target": "project", "entry": "manage"}
					c["operations"] = map[string]any{"secret": op}
					c["protocol_version"] = 1
					c["actor_id"] = uuid.New()
					switch tc.name {
					case "old":
						delete(c, "capabilities_version")
					case "wrong_device":
						r.Device = uuid.New()
					case "changed_workspace":
						c["workspace_id"] = uuid.New()
					case "changed_project":
						c["project_id"] = uuid.New()
					case "changed_session":
						r.Session = uuid.New()
					case "new_protocol":
						c["protocol_version"] = 2
					case "invalid_entry":
						delete(op, "entry")
					case "missing_actor":
						delete(c, "actor_id")
					case "unknown_status":
						op["status"] = "all"
					case "missing_reason":
						op["status"] = "denied"
					}
				}
				r.Context, _ = json.Marshal(c)
				json.NewEncoder(w).Encode(r)
			})
			if tc.code == 0 {
				p.Origin = "https://127.0.0.1:0"
			}
			var out bytes.Buffer
			err := queryCapabilities(p, device, &out)
			var got map[string]string
			if err == nil || json.Unmarshal(out.Bytes(), &got) != nil || len(got) != 2 || got["status"] != tc.want || got["next"] == "" {
				t.Fatalf("want %s, got %v %s", tc.want, err, &out)
			}
			for _, secret := range []string{"secret", project.String(), device.String(), session.String(), workspace.String(), p.Origin, p.Native} {
				if strings.Contains(out.String()+err.Error(), secret) {
					t.Error("private data in diagnostic")
				}
			}
		})
	}
}

func TestAccessChecksDiscoveredWorkspace(t *testing.T) {
	project, device := uuid.New(), uuid.New()
	p := capabilitiesFixture(t, project, uuid.NewString(), func(w http.ResponseWriter, action string) {
		if action != "status" {
			t.Error("used the changed workspace")
		}
		raw, _ := json.Marshal(map[string]any{"capabilities_version": 1, "workspace_id": uuid.New(), "project_id": project})
		json.NewEncoder(w).Encode(remote.Response{Session: uuid.New(), Device: device, Context: raw})
	})
	route := projectAccess{Device: device, Workspace: uuid.New(), Project: project}
	var out bytes.Buffer
	if err := routeCapabilities(p, route, &out); err == nil || !strings.Contains(out.String(), "target_mismatch") {
		t.Fatal("workspace drift accepted")
	}
	if _, _, err := initProfileStatus(p, route); err == nil {
		t.Fatal("bound a changed workspace")
	}
}

func TestAccessNeverChoosesAnotherRegistration(t *testing.T) {
	project, workspace := uuid.New(), uuid.New()
	a := projectAccess{Project: project, Workspace: workspace, Device: uuid.New(), Unified: true, Business: true}
	b := a
	b.Device = uuid.New()
	if _, err := pickRoute([]projectAccess{a, b}, project, uuid.Nil); err != errAmbiguous {
		t.Fatal("silently selected an Agent")
	}
	if _, err := pickRoute([]projectAccess{b}, project, a.Device); err != errDenied {
		t.Fatal("changed the assigned device")
	}
	b.Device = a.Device
	b.Workspace = uuid.New()
	if _, err := pickRoute([]projectAccess{a, b}, project, a.Device); err != errAmbiguous {
		t.Fatal("silently selected a workspace")
	}
}
