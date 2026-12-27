package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

// projectAccess exposes only routing information verified by live status.
type projectAccess struct {
	diagnostic *doctorStatus
	pending    bool
	// Keep the verified local slot private. A missing slot must not select
	// another registration for the same project.
	slot      string
	Manager   uuid.UUID `json:"managed_by,omitzero"`
	Project   uuid.UUID `json:"project_id"`
	Device    uuid.UUID `json:"device_id"`
	Origin    string    `json:"origin"`
	Explicit  bool      `json:"use_device_flag"`
	Unified   bool      `json:"unified_device"`
	Create    bool      `json:"project_create"`
	Business  bool      `json:"business_access"`
	Workspace uuid.UUID `json:"workspace_id,omitzero"`
}

type projectProbe struct {
	selection        *checkoutFile
	path, root       string
	pending          bool
	device, expected uuid.UUID
	access           projectAccess
	failure          string
}

func projects(dir, native string, out io.Writer, device uuid.UUID, mode string) error {
	if mode == "--access-read-only" {
		// Unlike --access, a Deck refresh must never consume a pending receipt.
		rows, _, err := probeAccess(dir, native, device)
		if err != nil {
			return err
		}
		type route struct {
			projectAccess
			Pending bool `json:"access_pending"`
		}
		result := make([]route, 0, len(rows))
		for _, row := range rows {
			result = append(result, route{row, row.pending})
		}
		return json.NewEncoder(out).Encode(result)
	}
	return discoverProjects(dir, native, out, device, mode, mode == "--access")
}

func probeAccess(dir, native string, device uuid.UUID) ([]projectAccess, map[string]int, error) {
	return probeSelection(dir, native, device, nil)
}

// Exclude unrelated profiles before contacting a Hub. Otherwise an offline
// project can mask a revoked grant on the selected checkout.
func probeSelection(dir, native string, device uuid.UUID, selection *checkoutFile) ([]projectAccess, map[string]int, error) {
	if dir == "" || native == "" {
		return nil, nil, invalid
	}
	probes := []projectProbe{}
	scan := func(root string, id uuid.UUID) error {
		add := func(path string, expected uuid.UUID) {
			for _, candidate := range []string{profilePath(path, native), devicePath(path)} {
				if _, err := os.Stat(candidate); !os.IsNotExist(err) {
					probes = append(probes, projectProbe{path: path, root: root, device: id, expected: expected, selection: selection})
					return
				}
			}
		}
		for _, folder := range productRoots(root) {
			base := filepath.Join(folder, "projects")
			entries, err := os.ReadDir(base)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			for _, entry := range entries {
				project, e := uuid.Parse(entry.Name())
				if e == nil && project != uuid.Nil && entry.IsDir() && project.String() == entry.Name() {
					add(filepath.Join(base, entry.Name()), project)
				}
			}
		}
		add(root, uuid.Nil)
		return nil
	}
	if err := scan(dir, device); err != nil {
		return nil, nil, err
	}
	if device == uuid.Nil {
		seen := map[string]bool{}
		for _, folder := range productRoots(dir) {
			entries, err := os.ReadDir(filepath.Join(folder, "devices"))
			if err != nil && !os.IsNotExist(err) {
				return nil, nil, err
			}
			for _, entry := range entries {
				id, e := uuid.Parse(entry.Name())
				if e == nil && id != uuid.Nil && entry.IsDir() && id.String() == entry.Name() && !seen[id.String()] {
					seen[id.String()] = true
					if err := scan(deviceDir(dir, id), id); err != nil {
						return nil, nil, err
					}
				}
			}
		}
	}
	probeProjects(probes, native, 10*time.Second, 4*time.Second)
	rows := []projectAccess{}
	failures := map[string]int{}
	for _, probe := range probes {
		if probe.failure != "" {
			if probe.failure != "shadowed" {
				failures[probe.failure]++
			}
			continue
		}
		rows = append(rows, probe.access)
	}
	if device == uuid.Nil {
		rows = managedRoutes(rows)
	}
	return rows, failures, nil
}
func discoverProjects(dir, native string, out io.Writer, device uuid.UUID, mode string, pickup bool) error {
	if dir == "" || native == "" {
		return invalid
	}
	probes := []projectProbe{}
	scan := func(root string, id uuid.UUID) error {
		add := func(path string, expected uuid.UUID) {
			for _, candidate := range []string{profilePath(path, native), devicePath(path)} {
				if _, err := os.Stat(candidate); !os.IsNotExist(err) {
					probes = append(probes, projectProbe{path: path, root: root, device: id, expected: expected})
					return
				}
			}
		}
		for _, folder := range productRoots(root) {
			base := filepath.Join(folder, "projects")
			entries, err := os.ReadDir(base)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			for _, entry := range entries {
				project, e := uuid.Parse(entry.Name())
				if e == nil && project != uuid.Nil && entry.IsDir() && project.String() == entry.Name() {
					add(filepath.Join(base, entry.Name()), project)
				}
			}
		}
		add(root, uuid.Nil)
		return nil
	}
	if err := scan(dir, device); err != nil {
		return err
	}
	if device == uuid.Nil {
		seen := map[string]bool{}
		for _, folder := range productRoots(dir) {
			entries, err := os.ReadDir(filepath.Join(folder, "devices"))
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			for _, entry := range entries {
				id, e := uuid.Parse(entry.Name())
				if e == nil && id != uuid.Nil && entry.IsDir() && id.String() == entry.Name() && !seen[id.String()] {
					seen[id.String()] = true
					if err := scan(deviceDir(dir, id), id); err != nil {
						return err
					}
				}
			}
		}
	}
	probeProjects(probes, native, 10*time.Second, 4*time.Second)
	if pickup {
		changed := false
		for _, probe := range probes {
			if !probe.pending || probe.failure != "" {
				continue
			}
			hub, err := threadProfile(probe.path, native)
			if err != nil || hub.Project != probe.access.Project || hub.Origin != probe.access.Origin {
				continue
			}
			if err = hub.syncAccess(probe.root, probe.access.Device, io.Discard); err == nil {
				changed = true
			}
		}
		if changed {
			return discoverProjects(dir, native, out, device, mode, false)
		}
	}
	rows := []projectAccess{}
	failures := map[string]int{}
	for _, probe := range probes {
		if probe.failure != "" {
			if probe.failure != "shadowed" {
				failures[probe.failure]++
			}
			continue
		}
		rows = append(rows, probe.access)
	}
	if mode == "--diagnostics" {
		state := "available"
		switch {
		case len(rows) > 0 && len(failures) > 0:
			state = "partial"
		case len(rows) == 0 && len(failures) == 0:
			state = "unconfigured"
		case len(rows) == 0:
			state = "unavailable"
		}
		return json.NewEncoder(out).Encode(map[string]any{"state": state, "verified": len(rows), "failures": failures})
	}
	if mode == "--access" {
		if device == uuid.Nil {
			rows = managedRoutes(rows)
		}
		return json.NewEncoder(out).Encode(rows)
	}
	ids := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for _, row := range rows {
		if !seen[row.Project] {
			ids = append(ids, row.Project)
			seen[row.Project] = true
		}
	}
	return json.NewEncoder(out).Encode(ids)
}

// Each worker owns a distinct result slot. Emit in discovery order.
func probeProjects(probes []projectProbe, native string, total, perProbe time.Duration) {
	deadline := time.Now().Add(total)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(4, len(probes)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				probe := &probes[i]
				probe.failure = probe.check(native, deadline, perProbe)
			}
		}()
	}
	for i := range probes {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}

func (probe *projectProbe) check(native string, deadline time.Time, limit time.Duration) string {
	if time.Until(deadline) <= 0 {
		return "timeout"
	}
	// A previous Witchup slot must not shadow a current WuMode decision,
	// including revocation, on discovery or automatic pickup.
	if probe.expected != uuid.Nil && probe.root != "" && probe.path != existingJoin(probe.root, "projects", probe.expected.String()) {
		return "shadowed"
	}
	selected := probe.selection
	if selected != nil && selected.ID != uuid.Nil && probe.expected != uuid.Nil && probe.expected != selected.ID {
		return "shadowed"
	}
	p, err := threadProfile(probe.path, native)
	if selected != nil && err == nil && ((selected.ID != uuid.Nil && p.Project != selected.ID) || (selected.HubURL != "" && p.Origin != selected.HubURL)) {
		return "shadowed"
	}
	if err != nil || p.Project == uuid.Nil || p.Token == "" || !validOrigin(p.Origin) || probe.expected != uuid.Nil && p.Project != probe.expected {
		return "invalid_profile"
	}
	if probe.expected == uuid.Nil {
		// A dedicated directory shadows the default even when it fails validation.
		shadowed := false
		for _, folder := range productRoots(probe.path) {
			if _, e := os.Stat(filepath.Join(folder, "projects", p.Project.String())); !os.IsNotExist(e) {
				shadowed = true
			}
		}
		if shadowed {
			return "shadowed"
		}
	}
	client, err := p.httpsClient()
	if err != nil {
		return "invalid_profile"
	}
	client.Timeout = min(limit, time.Until(deadline))
	if client.Timeout <= 0 {
		return "timeout"
	}
	start := time.Now()
	r, err := p.callWithClient(client, "status", remote.Request{})
	if err != nil {
		// Capabilities distinguishes the selected grant's cause. Keep the
		// existing aggregate categories for projects --diagnostics and init.
		if selected != nil {
			return capabilityProblem(err)
		}
		switch err {
		case errCredentialInactive, coreHTTPError(401):
			return "revoked_or_invalid"
		case coreHTTPError(403), coreHTTPError(404):
			return "access_denied"
		}
		if time.Since(start) >= client.Timeout {
			return "timeout"
		}
		return "probe_failed"
	}
	var c struct {
		Pending     bool            `json:"access_pending"`
		Manager     uuid.UUID       `json:"managed_by"`
		Project     uuid.UUID       `json:"project_id"`
		Unified     bool            `json:"unified_device"`
		Workspace   map[string]bool `json:"workspace_scopes"`
		WorkspaceID uuid.UUID       `json:"workspace_id"`
		Business    bool            `json:"business_access"`
	}
	if len(r.Context) > 0 && (json.Unmarshal(r.Context, &c) != nil || c.Project != p.Project) {
		if selected != nil && c.Project != uuid.Nil && c.Project != p.Project {
			return "target_mismatch"
		}
		return "probe_failed"
	}
	if probe.device != uuid.Nil && (probe.device != r.Device || !c.Unified) {
		return "device_mismatch"
	}
	probe.pending = c.Pending && c.Unified && r.CodexDevice
	probe.access = projectAccess{slot: probe.path, pending: c.Pending, Manager: c.Manager, Project: p.Project, Device: r.Device, Origin: p.Origin, Explicit: probe.device != uuid.Nil, Unified: c.Unified, Create: c.Workspace["project:create"], Business: c.Business, Workspace: c.WorkspaceID}
	if selected != nil && selected.diagnostic {
		var live doctorStatus
		if json.Unmarshal(r.Context, &live) != nil {
			return "invalid_response"
		}
		probe.access.diagnostic = &live
	}
	return ""
}

// Prefer a verified primary route. Explicit --device selection always exposes
// the original identity for a running execution, even after consolidation.
func managedRoutes(rows []projectAccess) []projectAccess {
	type key struct {
		origin          string
		project, device uuid.UUID
	}
	primary := map[key]bool{}
	for _, r := range rows {
		if r.Manager == r.Device && r.Unified {
			primary[key{r.Origin, r.Project, r.Device}] = true
		}
	}
	result := []projectAccess{}
	for _, r := range rows {
		if r.Device != r.Manager && primary[key{r.Origin, r.Project, r.Manager}] {
			continue
		}
		result = append(result, r)
	}
	return result
}
