package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

var errDenied = errors.New("access denied; identity was not changed")
var errUnresolved = errors.New("checkout project could not be resolved from Hub")
var errAmbiguous = errors.New("checkout project matched multiple authorized Hub projects")
var errOffline = errors.New("Hub unreachable")

type slugBinding struct {
	Slug       string    `json:"slug"`
	Project    uuid.UUID `json:"project_id"`
	Origin     string    `json:"origin"`
	Repository string    `json:"repository,omitempty"`
	VerifiedAt string    `json:"verified_at"`
}

type resolvedProject struct {
	Checkout checkoutFile
	Access   projectAccess
	Source   string
}

func slugMapPath(dir string) string {
	return productJoin(dir, "project-map.json")
}

func loadSlugMap(dir string) []slugBinding {
	raw, err := os.ReadFile(slugMapPath(dir))
	if err != nil {
		raw, err = os.ReadFile(legacyJoin(dir, "project-map.json"))
		if err != nil {
			return nil
		}
	}
	var rows []slugBinding
	if json.Unmarshal(raw, &rows) != nil {
		return nil
	}
	return rows
}

func saveSlugMap(dir string, rows []slugBinding) error {
	if err := os.MkdirAll(productRoot(dir), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(slugMapPath(dir), append(raw, '\n'), 0600)
}

func rememberSlug(dir string, row slugBinding) error {
	rows := loadSlugMap(dir)
	next := []slugBinding{row}
	for _, old := range rows {
		if old.Slug == row.Slug && old.Origin == row.Origin {
			continue
		}
		next = append(next, old)
	}
	return saveSlugMap(dir, next)
}

func lookupSlug(dir, origin, slug string) (slugBinding, bool) {
	for _, row := range loadSlugMap(dir) {
		if row.Slug == slug && (origin == "" || row.Origin == origin) && row.Project != uuid.Nil {
			return row, true
		}
	}
	return slugBinding{}, false
}

func pickRoute(rows []projectAccess, project, pinned uuid.UUID) (projectAccess, error) {
	var matched []projectAccess
	for _, row := range rows {
		if row.Project != project {
			continue
		}
		if pinned != uuid.Nil && row.Device != pinned {
			continue
		}
		if len(matched) > 0 && (matched[0].Origin != row.Origin || matched[0].Workspace != row.Workspace) {
			return projectAccess{}, errAmbiguous
		}
		matched = append(matched, row)
	}
	if len(matched) == 0 {
		return projectAccess{}, errDenied
	}
	for _, row := range matched {
		if row.Unified && (row.Manager == uuid.Nil || row.Manager == row.Device) {
			return row, nil
		}
	}
	return matched[0], nil
}

func profileFor(dir, native string, route projectAccess) (profile, string, error) {
	roots := []string{dir}
	if route.Device != uuid.Nil {
		roots = append([]string{deviceDir(dir, route.Device)}, roots...)
	}
	for _, root := range roots {
		slot := existingJoin(root, "projects", route.Project.String())
		if _, err := os.Stat(slot); os.IsNotExist(err) {
			slot = root
		}
		p, err := threadProfile(slot, native)
		if err == nil && p.Project == route.Project {
			return p, root, nil
		}
	}
	return profile{}, "", invalid
}

type resolveOptions struct {
	Pinned   uuid.UUID
	ReadOnly bool
}

func overviewInfo(p profile) (repoName, instructionRevision string, err error) {
	out, err := p.call("overview", remote.Request{})
	if err != nil {
		return "", "", err
	}
	var ctx struct {
		Repository struct {
			Name         string `json:"name"`
			CanonicalURL string `json:"canonical_url"`
		} `json:"Repository"`
		InstructionRevision string `json:"instruction_revision"`
		Instructions        struct {
			Revision string `json:"revision"`
			Version  string `json:"version"`
		} `json:"instructions"`
	}
	if json.Unmarshal(out.Context, &ctx) != nil {
		return "", "", invalid
	}
	if ctx.Repository.Name != "" {
		repoName = ctx.Repository.Name
	} else if ctx.Repository.CanonicalURL != "" {
		repoName = githubFullName(ctx.Repository.CanonicalURL)
	}
	switch {
	case ctx.InstructionRevision != "":
		instructionRevision = ctx.InstructionRevision
	case ctx.Instructions.Revision != "":
		instructionRevision = ctx.Instructions.Revision
	case ctx.Instructions.Version != "":
		instructionRevision = ctx.Instructions.Version
	}
	return repoName, instructionRevision, nil
}

func overviewRepository(p profile) (string, error) {
	name, _, err := overviewInfo(p)
	return name, err
}

func resolveCheckout(dir, native, cwd string, pinned uuid.UUID) (resolvedProject, error) {
	return resolveCheckoutWithOptions(dir, native, cwd, resolveOptions{Pinned: pinned})
}

func resolveCheckoutWithOptions(dir, native, cwd string, opts resolveOptions) (resolvedProject, error) {
	checkout, err := findCheckout(cwd)
	if err != nil {
		return resolvedProject{}, err
	}
	rows, failures, err := probeSelection(dir, native, uuid.Nil, &checkout)
	if err != nil {
		return resolvedProject{}, err
	}
	if len(rows) == 0 {
		if len(failures) > 0 {
			for reason := range failures {
				if reason != "offline" && reason != "timeout" {
					return resolvedProject{}, errDenied
				}
			}
			return resolvedProject{}, errOffline
		}
		return resolvedProject{}, errDenied
	}
	return resolveCheckoutFromRows(dir, native, checkout, rows, opts)
}

func resolveCheckoutFromRows(dir, native string, checkout checkoutFile, rows []projectAccess, opts resolveOptions) (resolvedProject, error) {
	if checkout.HubURL != "" {
		pinned := make([]projectAccess, 0, len(rows))
		for _, row := range rows {
			if row.Origin == checkout.HubURL {
				pinned = append(pinned, row)
			}
		}
		if len(pinned) == 0 {
			return resolvedProject{}, errDenied
		}
		rows = pinned
	}
	project := checkout.ID
	source := "project_id"
	if checkout.HubURL != "" {
		source = "config"
	}
	if project == uuid.Nil && checkout.Slug != "" {
		if bound, ok := lookupSlug(dir, rows[0].Origin, checkout.Slug); ok {
			project = bound.Project
			source = "slug-map"
		}
	}
	if project == uuid.Nil && checkout.Remote != "" {
		var matched []projectAccess
		seen := map[uuid.UUID]bool{}
		overviewFailures := 0
		overviewCount := 0
		for _, row := range rows {
			if seen[row.Project] {
				continue
			}
			seen[row.Project] = true
			p, _, err := profileFor(dir, native, row)
			if err != nil {
				continue
			}
			overviewCount++
			name, err := overviewRepository(p)
			if err != nil {
				if err == coreHTTPError(401) || err == coreHTTPError(403) {
					return resolvedProject{}, errDenied
				}
				overviewFailures++
				continue
			}
			if remoteMatches(checkout.Remote, name) {
				matched = append(matched, row)
			}
		}
		if len(matched) > 1 {
			return resolvedProject{}, errAmbiguous
		}
		if len(matched) == 0 {
			if overviewCount > 0 && overviewFailures == overviewCount {
				return resolvedProject{}, errOffline
			}
			return resolvedProject{}, errUnresolved
		}
		project = matched[0].Project
		source = "hub-repository"
	}
	if project == uuid.Nil {
		return resolvedProject{}, errUnresolved
	}
	if checkout.ID != uuid.Nil && checkout.ID != project {
		return resolvedProject{}, invalid
	}
	route, err := pickRoute(rows, project, opts.Pinned)
	if err != nil {
		return resolvedProject{}, err
	}
	if checkout.Slug != "" {
		p, _, err := profileFor(dir, native, route)
		if err != nil {
			return resolvedProject{}, err
		}
		name, overviewErr := overviewRepository(p)
		if overviewErr == coreHTTPError(401) || overviewErr == coreHTTPError(403) {
			return resolvedProject{}, errDenied
		}
		if checkout.Remote != "" && overviewErr == nil && name != "" && !remoteMatches(checkout.Remote, name) {
			return resolvedProject{}, invalid
		}
		if !opts.ReadOnly {
			_ = rememberSlug(dir, slugBinding{Slug: checkout.Slug, Project: project, Origin: route.Origin, Repository: name, VerifiedAt: time.Now().UTC().Format(time.RFC3339)})
		}
	}
	return resolvedProject{Checkout: checkout, Access: route, Source: source}, nil
}

func skipCheckout(args []string) bool {
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "--device", "--project", "projects", "connect", "project", "init", "execution", "doctor", "skill", "idea-draft", "desktop", "resume-ticket", "resume-link", "open-uri", "register-uri":
		return true
	default:
		return false
	}
}

func applyCheckout(args []string, dir, native string) ([]string, uuid.UUID, error) {
	if skipCheckout(args) || native == "" {
		return args, uuid.Nil, nil
	}
	pinned := uuid.Nil
	if state, ok := checkoutExecution(dir, native); ok {
		pinned = state.Device
	}
	resolved, err := resolveCheckout(dir, native, "", pinned)
	if errors.Is(err, errNoCheckout) {
		return args, uuid.Nil, nil
	}
	if err != nil {
		if errors.Is(err, errOffline) && (args[0] == "note" || args[0] == "done" || args[0] == "sync") {
			if state, ok := checkoutExecution(dir, native); ok && state.Project != uuid.Nil {
				prefix := []string{}
				if state.Device != uuid.Nil {
					prefix = append(prefix, "--device", state.Device.String())
				}
				prefix = append(prefix, "--project", state.Project.String())
				return append(prefix, args...), state.Device, nil
			}
		}
		return nil, uuid.Nil, err
	}
	prefix := []string{}
	if resolved.Access.Explicit {
		prefix = append(prefix, "--device", resolved.Access.Device.String())
	}
	prefix = append(prefix, "--project", resolved.Access.Project.String())
	return append(prefix, args...), resolved.Access.Device, nil
}

func projectCommand(dir, native string, out io.Writer) error {
	resolved, err := resolveCheckout(dir, native, "", uuid.Nil)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(map[string]any{
		"project_id":      resolved.Access.Project,
		"project_slug":    resolved.Checkout.Slug,
		"device_id":       resolved.Access.Device,
		"origin":          resolved.Access.Origin,
		"source":          resolved.Source,
		"checkout":        resolved.Checkout.Root,
		"unified":         resolved.Access.Unified,
		"use_device":      resolved.Access.Explicit,
		"workspace_id":    resolved.Access.Workspace,
		"business_access": resolved.Access.Business,
	})
}

func checkoutExecution(dir, native string) (executionState, bool) {
	checkout, err := findCheckout("")
	if err != nil {
		return executionState{}, false
	}
	states := loadExecutions(dir)
	var found executionState
	count := 0
	for _, state := range states {
		if state.Checkout == checkout.Root && state.Native == native && state.Execution != uuid.Nil {
			found = state
			count++
		}
	}
	return found, count == 1
}

func executionPath(dir string, id uuid.UUID) string {
	return productJoin(dir, "executions", id.String()+".json")
}
