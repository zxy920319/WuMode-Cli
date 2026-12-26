package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestPickupRejectsChangedTarget(t *testing.T) {
	project, workspace, device, session, actor := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct{ name, want string }{
		{"actor", "target_mismatch"}, {"workspace", "target_mismatch"}, {"session", "target_mismatch"}, {"revoked", "credential_inactive"}, {"permission", "unauthorized"}, {"version", "unsupported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := capabilitiesFixture(t, project, uuid.NewString(), func(w http.ResponseWriter, action string) {
				r := remote.Response{Device: device, Session: session, CodexDevice: true}
				c := map[string]any{"project_id": project, "workspace_id": workspace, "business_access": true, "unified_device": true, "capabilities_version": 1}
				if tc.name == "workspace" {
					c["workspace_id"] = uuid.New()
				}
				if tc.name == "version" {
					c["capabilities_version"] = 2
				}
				if action == "manage" {
					if tc.name == "revoked" {
						w.WriteHeader(401)
						json.NewEncoder(w).Encode(map[string]string{"machine_code": "credential_inactive"})
						return
					}
					op := map[string]string{"status": "available", "target": "project", "entry": "overview"}
					c["operations"] = map[string]any{"board.overview": op}
					c["actor_id"] = actor
					c["protocol_version"] = 1
					switch tc.name {
					case "session":
						r.Session = uuid.New()
					case "actor":
						c["actor_id"] = uuid.New()
					case "permission":
						op["status"] = "denied"
						op["reason"] = "restricted"
						op["next"] = "check scope"
					}
				}
				r.Context, _ = json.Marshal(c)
				json.NewEncoder(w).Encode(r)
			})
			if err := p.verifyPickup(device, workspace, actor); err == nil || capabilityProblem(err) != tc.want {
				t.Fatalf("expected %s, got %v", tc.want, err)
			}
		})
	}
}
