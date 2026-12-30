package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestCheckoutCapabilitiesDoesNotProbeAnotherProject(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	checkout := t.TempDir()
	t.Chdir(checkout)
	project := uuid.New()
	if err := os.Mkdir(".wumode", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(".wumode", "project.yaml"), []byte("project_id: "+project.String()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{project, uuid.New()} {
		p := capabilitiesFixture(t, id, native, func(w http.ResponseWriter, action string) {
			if id != project || action != "status" {
				t.Error("probed unrelated project or retried after refusal")
			}
			w.WriteHeader(401)
			json.NewEncoder(w).Encode(map[string]string{"machine_code": "credential_inactive", "private": "secret"})
		})
		slot := filepath.Join(dir, "WuMode", "projects", id.String())
		if err := save(profilePath(slot, native), p); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	err := run([]string{"capabilities"}, dir, native, nil, &out)
	var got map[string]string
	if err == nil || json.Unmarshal(out.Bytes(), &got) != nil || got["status"] != "credential_inactive" || strings.Contains(out.String(), "secret") {
		t.Fatalf("incorrect diagnosis %v %s", err, &out)
	}
}

func TestCapabilitiesCommand(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	checkout := t.TempDir()
	t.Chdir(checkout)
	device, actor, session := uuid.New(), uuid.New(), uuid.New()
	a, b := uuid.New(), uuid.New()
	targets := map[uuid.UUID]uuid.UUID{a: uuid.New(), b: uuid.New()}
	for project, workspace := range targets {
		p := capabilitiesFixture(t, project, native, func(w http.ResponseWriter, action string) {
			c := map[string]any{"project_id": project, "workspace_id": workspace, "secret": "secret"}
			switch action {
			case "status":
				c["capabilities_version"] = 1
				c["access_pending"] = true
				c["managed_by"] = device
				c["unified_device"] = true
			case "overview":
				c["repository"] = map[string]string{"name": "demo"}
			case "manage":
				c["protocol_version"] = 1
				c["actor_id"] = actor
				c["operations"] = map[string]any{
					"waza.list":          map[string]string{"status": "unsupported", "reason": "no_agent_route", "next": "Check Hub version.", "target": "workspace"},
					"automation.publish": map[string]string{"status": "denied", "reason": "missing_automation_right", "next": "Check access.", "target": "project", "entry": "manage automation admin publish"},
					"ticket.list":        map[string]string{"status": "available", "entry": "history", "target": "project", "secret": "secret"},
					"ticket.accept":      map[string]string{"status": "owner_required", "reason": "owner_decision", "next": "Ask owner.", "target": "project"},
					"git.merge":          map[string]string{"status": "conditional", "reason": "external_check", "next": "Wait for CI.", "target": "project"},
				}
			default:
				t.Errorf("unexpected request %s", action)
			}
			raw, _ := json.Marshal(c)
			json.NewEncoder(w).Encode(remote.Response{Session: session, Device: device, CodexDevice: true, Context: raw, LocalPath: "secret"})
		})
		p.Native = ""
		slot := filepath.Join(deviceDir(dir, device), "WuMode", "projects", project.String())
		if err := save(devicePath(slot), p); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id uuid.UUID, args ...string) {
		t.Helper()
		var out bytes.Buffer
		if exe := productEnv("TEST_CLIENT_EXE"); exe != "" {
			if !filepath.IsAbs(exe) {
				t.Fatal("WUMODE_TEST_CLIENT_EXE must be an absolute path")
			}
			cmd := exec.Command(exe, args...)
			cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "CODEX_THREAD_ID="+native)
			cmd.Stdout = &out
			if err := cmd.Run(); err != nil {
				t.Fatalf("capabilities: %v: %s", err, &out)
			}
		} else if err := run(args, dir, native, nil, &out); err != nil {
			t.Fatalf("%v: %s", err, &out)
		}
		var r capabilityResult
		if json.Unmarshal(out.Bytes(), &r) != nil || r.Device != device || r.Session != session || r.Context.Workspace != targets[id] || r.Context.Project != id || r.Context.Actor != actor || strings.Contains(out.String(), "secret") {
			t.Fatal("wrong target or disclosure", out.String())
		}
		ops := r.Context.Operations
		if len(ops) != 5 || ops["waza.list"].Status != "unsupported" || ops["automation.publish"].Reason != "missing_automation_right" || ops["ticket.list"].Entry != "history" {
			t.Fatal("incorrect capability report")
		}
		if id == b {
			t.Log(out.String())
		}
	}
	for _, id := range []uuid.UUID{a, b} {
		check(id, "--device", device.String(), "--project", id.String(), "capabilities")
	}
	if err := os.Mkdir(filepath.Join(checkout, ".wumode"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(checkout, ".wumode", "project.yaml")
	if err := os.WriteFile(path, []byte("project_id: "+a.String()+"\nproject_slug: demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(a, "capabilities")
	var rejected bytes.Buffer
	if err := run([]string{"capabilities", "extra"}, dir, native, nil, &rejected); err == nil {
		t.Fatal("unexpected argument accepted")
	}
	for _, file := range []string{slugMapPath(dir), filepath.Join(checkout, ".wumode", "config.json")} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Error("read changed configuration")
		}
	}
}
