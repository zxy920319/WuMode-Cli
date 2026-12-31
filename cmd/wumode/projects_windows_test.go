package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsolatedProjects(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	device := uuid.New()
	a, b := uuid.New(), uuid.New()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in remote.Request
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Native != native || r.Header.Get("Authorization") != "Bearer "+in.Project.String() {
			t.Error("wrong project credential")
		}
		w.Header().Set("WuMode-Version", remote.Version)
		c, _ := json.Marshal(map[string]any{"project_id": in.Project, "unified_device": true, "workspace_scopes": map[string]bool{"project:create": true}})
		json.NewEncoder(w).Encode(remote.Response{Session: in.Project, Device: device, Context: c})
	}))
	defer server.Close()
	for _, id := range []uuid.UUID{a, b} {
		root := dir
		if id == b {
			root = filepath.Join(dir, "WuMode", "projects", id.String())
		}
		if err := save(profilePath(root, native), profile{Origin: server.URL, Project: id, Native: native, Token: id.String(), Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := run([]string{"projects"}, dir, native, nil, &buf); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{a, b} {
		if !bytes.Contains(buf.Bytes(), []byte(id.String())) {
			t.Fatal("missing authorized project")
		}
		var out bytes.Buffer
		if err := run([]string{"--project", id.String(), "status"}, dir, native, nil, &out); err != nil || !bytes.Contains(out.Bytes(), []byte(id.String())) {
			t.Fatal("project switch failed", err)
		}
	}
	if run([]string{"--project", b.String(), "status"}, dir, uuid.NewString(), nil, &buf) == nil {
		t.Fatal("borrowed another session")
	}
	for _, id := range []uuid.UUID{device, uuid.New()} {
		root := filepath.Join(deviceDir(dir, id), "WuMode", "projects", b.String())
		if err := save(devicePath(root), profile{Origin: server.URL, Project: b, Token: b.String(), Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
			t.Fatal(err)
		}
	}
	buf.Reset()
	if err := run([]string{"projects", "--access"}, dir, native, nil, &buf); err != nil {
		t.Fatal(err)
	}
	var rows []projectAccess
	if json.Unmarshal(buf.Bytes(), &rows) != nil || len(rows) != 3 || rows[2] != (projectAccess{Project: b, Device: device, Origin: server.URL, Explicit: true, Unified: true, Create: true}) {
		t.Fatal("incorrect discovery")
	}
	buf.Reset()
	if err := run([]string{"projects"}, dir, native, nil, &buf); err != nil || bytes.Count(buf.Bytes(), []byte(b.String())) != 1 {
		t.Fatal("duplicate project")
	}
}

func TestProjectDiagnostics(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	diagnose := func() string {
		var buf bytes.Buffer
		if err := run([]string{"projects", "--diagnostics"}, dir, native, nil, &buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if !bytes.Contains([]byte(diagnose()), []byte("unconfigured")) {
		t.Fatal("empty config")
	}
	good, revoked, device := uuid.New(), uuid.New(), uuid.New()
	var live, peak atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		var in remote.Request
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Error("decode")
			return
		}
		switch in.Project {
		case revoked:
			w.WriteHeader(401)
		case good:
			json.NewEncoder(w).Encode(remote.Response{Session: in.Project, Device: device})
		default:
			n := live.Add(1)
			defer live.Add(-1)
			for prev := peak.Load(); n > prev && !peak.CompareAndSwap(prev, n); prev = peak.Load() {
			}
			<-r.Context().Done()
		}
	}))
	defer server.Close()
	makeProbe := func(id uuid.UUID) projectProbe {
		root := filepath.Join(dir, "WuMode", "projects", id.String())
		if err := save(profilePath(root, native), profile{Origin: server.URL, Project: id, Native: native, Token: "private-token", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
			t.Fatal(err)
		}
		return projectProbe{path: root, expected: id}
	}
	makeProbe(good)
	makeProbe(revoked)
	got := diagnose()
	var cat bytes.Buffer
	if err := run([]string{"projects", "--catalog"}, dir, native, nil, &cat); err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Routes   []projectAccess
		Failures []routeIssue
	}
	if json.Unmarshal(cat.Bytes(), &snapshot) != nil || len(snapshot.Routes) != 1 || len(snapshot.Failures) != 1 || snapshot.Failures[0].Reason != "unauthorized" || snapshot.Failures[0].Origin != server.URL || bytes.Contains(cat.Bytes(), []byte("private-token")) {
		t.Fatal("incorrect partial catalog")
	}
	for _, secret := range []string{"private-token", server.URL, revoked.String(), good.String(), device.String()} {
		if bytes.Contains([]byte(got), []byte(secret)) {
			t.Fatal("diagnostic disclosure")
		}
	}
	if !bytes.Contains([]byte(got), []byte("partial")) || !bytes.Contains([]byte(got), []byte("unauthorized")) {
		t.Fatal(got)
	}
	probes := []projectProbe{makeProbe(uuid.New()), makeProbe(good), makeProbe(revoked)}
	for range 10 {
		probes = append(probes, makeProbe(uuid.New()))
	}
	start := time.Now()
	probeProjects(probes, native, time.Second, 750*time.Millisecond)
	if time.Since(start) > 2*time.Second || peak.Load() < 2 || peak.Load() > 4 || probes[0].failure != "timeout" || probes[1].access.Project != good || probes[2].failure != "unauthorized" || probes[len(probes)-1].failure != "timeout" {
		t.Fatal("probe budget or classification", peak.Load(), probes[0].failure, probes[2].failure)
	}
}

func TestRevokedProfileShadowsLegacyAccess(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	id := uuid.New()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		if r.Header.Get("Authorization") != "Bearer current" || r.URL.Path != remote.Prefix+"status" {
			t.Error("contacted Hub with stale profile or attempted a write")
		}
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]string{"machine_code": "credential_inactive"})
	}))
	defer server.Close()
	p := profile{Origin: server.URL, Project: id, Token: "current", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	slot := productJoin(dir, "projects", id.String())
	if err := save(devicePath(slot), p); err != nil {
		t.Fatal(err)
	}
	p.Token = "old"
	if err := save(devicePath(filepath.Join(dir, "other", "projects", id.String())), p); err != nil {
		t.Fatal(err)
	}
	p.Native = native
	if err := save(filepath.Join(slot, "other", filepath.Base(profilePath(slot, native))), p); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"projects", "--access"}, dir, native, nil, &out); err != nil || out.String() != "[]\n" {
		t.Fatal("revoked slot visible", err)
	}
	out.Reset()
	if err := run([]string{"projects", "--catalog"}, dir, native, nil, &out); err != nil || !bytes.Contains(out.Bytes(), []byte("credential_inactive")) {
		t.Fatal("lost explicit inactive reason")
	}
	out.Reset()
	if err := run([]string{"--project", id.String(), "capabilities"}, dir, native, nil, &out); err == nil || !bytes.Contains(out.Bytes(), []byte("credential_inactive")) {
		t.Fatal("lost revocation diagnosis")
	}
}

func TestApprovedAccessPickup(t *testing.T) {
	dir, native := t.TempDir(), uuid.NewString()
	d, a, b := uuid.New(), uuid.New(), uuid.New()
	var picked, acked atomic.Bool
	workspace, actor, receipt := uuid.New(), uuid.New(), uuid.New()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WuMode-Version", remote.Version)
		if r.URL.Path == remote.Prefix+"sync-access" {
			var request struct {
				ReceiptVersion int
				Native         string
				Acknowledge    uuid.UUID
			}
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.ReceiptVersion != 1 || request.Native != native || r.Header.Get("Authorization") != "Bearer fixture-primary" {
				t.Error("wrong protocol")
			}
			if request.Acknowledge == receipt {
				acked.Store(true)
				json.NewEncoder(w).Encode(bundle{Device: d})
				return
			}
			if picked.Swap(true) {
				t.Error("wrong pickup")
			}
			json.NewEncoder(w).Encode(bundle{Device: d, Receipt: receipt, Hub: map[uuid.UUID]string{b: "fixture-new"}, Memory: map[uuid.UUID]string{b: "fixture-memory"}})
			return
		}
		var in remote.Request
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Native != native || r.Header.Get("Authorization") != "Bearer "+map[uuid.UUID]string{a: "fixture-primary", b: "fixture-new"}[in.Project] {
			t.Error("route mismatch")
		}
		c, _ := json.Marshal(map[string]any{"project_id": in.Project, "managed_by": d, "unified_device": true, "access_pending": in.Project == a && !picked.Load(), "workspace_id": workspace, "actor_id": actor, "capabilities_version": 1, "access_receipt_version": 1, "protocol_version": 1, "operations": map[string]any{"board.overview": map[string]string{"entry": "overview", "status": "available", "target": "project"}}})
		json.NewEncoder(w).Encode(remote.Response{Session: in.Project, Device: d, CodexDevice: true, Context: c})
	}))
	defer server.Close()
	root := deviceDir(dir, d)
	slot := filepath.Join(root, "WuMode", "projects", a.String())
	if err := save(devicePath(slot), profile{Origin: server.URL, Project: a, Token: "fixture-primary", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"projects", "--access-read-only"}, dir, native, nil, &out); err != nil || picked.Load() || !bytes.Contains(out.Bytes(), []byte(`"access_pending":true`)) {
		t.Fatalf("preview consumed pickup or hid pending: %v %s", err, out.String())
	}
	out.Reset()
	if err := run([]string{"projects", "--access"}, dir, native, nil, &out); err != nil {
		t.Fatal(err)
	}
	var routes []projectAccess
	if json.Unmarshal(out.Bytes(), &routes) != nil || !picked.Load() || !acked.Load() || len(routes) != 2 || bytes.Contains(out.Bytes(), []byte("fixture-")) {
		t.Fatal("missing or unsafe pickup")
	}
	if m, e := load(filepath.Join(root, "WuMode", "products", "memory", b.String()+".dpapi")); e != nil || m.Native != d.String() || m.Token != "fixture-memory" {
		t.Fatal("product slot")
	}
	alias := routes[0]
	alias.Device = uuid.New()
	if len(managedRoutes(append(routes, alias))) != 2 || len(managedRoutes([]projectAccess{alias})) != 1 {
		t.Fatal("alias routing")
	}
}
