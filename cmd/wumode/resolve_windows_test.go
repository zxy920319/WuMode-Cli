package main

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestResolveCheckoutUsesProjectIDAndUnifiedDevice(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Witchup-Version", remote.Version)
		var in remote.Request
		_ = json.NewDecoder(r.Body).Decode(&in)
		ctx, _ := json.Marshal(map[string]any{
			"project_id":       in.Project,
			"managed_by":       device,
			"unified_device":   true,
			"Repository":       map[string]any{"name": "example/demo"},
			"workspace_scopes": map[string]bool{},
		})
		_ = json.NewEncoder(w).Encode(remote.Response{Session: in.Project, Device: device, Context: ctx})
	}))
	defer server.Close()
	slot := filepath.Join(deviceDir(dir, device), "WuMode", "projects", project.String())
	if err := save(devicePath(slot), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".wumode"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".wumode", "project.yaml"), []byte("project_id: "+project.String()+"\nproject_slug: demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := resolveCheckout(dir, native, checkout, uuid.Nil)
	if err != nil || got.Access.Project != project || got.Access.Device != device || !got.Access.Unified {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestResolveCheckoutMatchesHubRepositoryForSlug(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Witchup-Version", remote.Version)
		var in remote.Request
		_ = json.NewDecoder(r.Body).Decode(&in)
		ctx, _ := json.Marshal(map[string]any{
			"project_id":       in.Project,
			"managed_by":       device,
			"unified_device":   true,
			"Repository":       map[string]any{"name": "example/demo"},
			"workspace_scopes": map[string]bool{},
		})
		_ = json.NewEncoder(w).Encode(remote.Response{Session: in.Project, Device: device, Context: ctx})
	}))
	defer server.Close()
	slot := filepath.Join(deviceDir(dir, device), "WuMode", "projects", project.String())
	if err := save(devicePath(slot), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".witchup"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".witchup", "project.yaml"), []byte("project_slug: demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init"},
		{"remote", "add", "origin", "https://github.com/example/demo.git"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = checkout
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s %v", args, out, err)
		}
	}
	got, err := resolveCheckout(dir, native, checkout, uuid.Nil)
	if err != nil || got.Access.Project != project || got.Source != "hub-repository" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestResolveCheckoutDoesNotRetryAfterDenial(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	project, device := uuid.New(), uuid.New()
	var hits int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Witchup-Version", remote.Version)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	slot := filepath.Join(deviceDir(dir, device), "WuMode", "projects", project.String())
	if err := save(devicePath(slot), profile{Origin: server.URL, Project: project, Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".witchup"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".witchup", "project.yaml"), []byte("project_id: "+project.String()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveCheckout(dir, native, checkout, uuid.Nil); err == nil {
		t.Fatal("denied access succeeded")
	}
	if hits == 0 {
		t.Fatal("hub was not asked")
	}
}
