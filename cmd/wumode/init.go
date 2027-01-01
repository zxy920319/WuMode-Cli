package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type initCandidate struct {
	ProjectID  string `json:"project_id"`
	Origin     string `json:"origin,omitempty"`
	Repository string `json:"repository,omitempty"`
}

type initResult struct {
	Status        string          `json:"status"`
	ProjectID     string          `json:"project_id,omitempty"`
	Slug          string          `json:"slug,omitempty"`
	HubURL        string          `json:"hub_url,omitempty"`
	ConfigPath    string          `json:"config_path,omitempty"`
	Next          string          `json:"next"`
	Candidates    []initCandidate `json:"candidates,omitempty"`
	MissingScopes []string        `json:"missing_scopes,omitempty"`
}

func writeInitResult(out io.Writer, result initResult) error {
	return json.NewEncoder(out).Encode(result)
}

func failInit(out io.Writer, result initResult) error {
	if err := writeInitResult(out, result); err != nil {
		return err
	}
	return fmt.Errorf("wumode init: %s\nNext step: %s", result.Status, result.Next)
}

func classifyNoAccess(failures map[string]int) string {
	hasDenied := failures["credential_inactive"] > 0 || failures["unauthorized"] > 0 || failures["access_denied"] > 0
	hasOffline := failures["timeout"] > 0 || failures["probe_failed"] > 0
	if hasOffline && !hasDenied {
		return "offline"
	}
	return "denied"
}

func initDeniedNext(failures map[string]int) string {
	switch {
	case len(failures) == 0:
		return "wumode connect <https-origin> <branch>"
	case failures["credential_inactive"] > 0 || failures["unauthorized"] > 0 || failures["access_denied"] > 0:
		return "check this device and Agent in Hub Access management before retrying"
	default:
		return "wumode projects --diagnostics"
	}
}

func collectInitCandidates(native string, rows []projectAccess) []initCandidate {
	seen := map[string]bool{}
	out := make([]initCandidate, 0, len(rows))
	for _, row := range rows {
		key := row.Origin + "\x00" + row.Project.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		candidate := initCandidate{ProjectID: row.Project.String(), Origin: row.Origin}
		if p, err := profileFor(native, row); err == nil {
			if name, err := overviewRepository(p); err == nil {
				candidate.Repository = name
			}
		}
		out = append(out, candidate)
	}
	return out
}

type initOptions struct {
	Origin              string
	Expected            uuid.UUID
	ShowBinding, Unlink bool
	Project             uuid.UUID
	Relink              bool
	NonInteractive      bool
	List                bool
}

func parseInitArgs(args []string) (initOptions, error) {
	var options initOptions
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--origin":
			if i+1 >= len(args) || options.Origin != "" || !validOrigin(args[i+1]) {
				return initOptions{}, invalid
			}
			i++
			options.Origin = args[i]
		case "--relink":
			options.Relink = true
		case "--non-interactive":
			options.NonInteractive = true
		case "--list":
			options.List = true
		case "--show-binding":
			options.ShowBinding = true
		case "--unlink":
			options.Unlink = true
		case "--expected-project-id", "--project-id":
			if i+1 >= len(args) {
				return initOptions{}, invalid
			}
			id, err := uuid.Parse(args[i+1])
			if err != nil || id == uuid.Nil || id.String() != args[i+1] {
				return initOptions{}, invalid
			}
			field := &options.Project
			if args[i] == "--expected-project-id" {
				field = &options.Expected
			}
			if *field != uuid.Nil && *field != id {
				return initOptions{}, invalid
			}
			*field = id
			i++
		default:
			return initOptions{}, invalid
		}
	}
	if options.Origin != "" && (!options.Relink || options.Project == uuid.Nil || options.Expected != options.Project) {
		return initOptions{}, invalid
	}
	if options.ShowBinding && len(args) != 1 || options.Unlink && (options.Relink || options.Project == uuid.Nil) ||
		options.Expected != uuid.Nil && !options.Relink || options.Relink && options.NonInteractive && options.Expected == uuid.Nil {
		return initOptions{}, invalid
	}
	if options.Relink && options.Project == uuid.Nil || options.List && (options.Project != uuid.Nil || options.Relink) {
		return initOptions{}, invalid
	}
	return options, nil
}

func rowsAtOrigin(rows []projectAccess, origin string) []projectAccess {
	if origin == "" {
		return rows
	}
	out := make([]projectAccess, 0, len(rows))
	for _, row := range rows {
		if row.Origin == origin {
			out = append(out, row)
		}
	}
	return out
}

func initRoute(rows []projectAccess, project, pinned uuid.UUID) (projectAccess, error) {
	matches := make([]projectAccess, 0, len(rows))
	origins := map[string]bool{}
	for _, row := range rows {
		if row.Project != project || pinned != uuid.Nil && row.Device != pinned && row.Manager != pinned {
			continue
		}
		matches = append(matches, row)
		origins[row.Origin] = true
	}
	if len(matches) == 0 {
		return projectAccess{}, errDenied
	}
	if len(origins) != 1 {
		return projectAccess{}, errAmbiguous
	}
	return pickRoute(matches, project, pinned)
}

func rememberedProjectSlug(dir, origin string, project uuid.UUID) string {
	for _, row := range loadSlugMap(dir) {
		if row.Project == project && row.Origin == origin && validSlug(row.Slug) {
			return row.Slug
		}
	}
	return ""
}

func initProfileStatus(p profile, route projectAccess) (string, []string, error) {
	response, err := p.call("status", remote.Request{})
	if err != nil {
		return "", nil, err
	}
	var status struct {
		WorkspaceID   uuid.UUID       `json:"workspace_id"`
		Business      bool            `json:"business_access"`
		ProjectID     uuid.UUID       `json:"project_id"`
		Pending       bool            `json:"access_pending"`
		ProjectScopes map[string]bool `json:"project_scopes"`
	}
	if json.Unmarshal(response.Context, &status) != nil || status.ProjectID != p.Project || response.Device != route.Device || status.WorkspaceID != route.Workspace {
		return "", nil, invalid
	}
	required := []string{"read", "plan:write", "claim", "execution:start", "execution:report", "execution:complete"}
	missing := []string{}
	for _, scope := range required {
		if !status.ProjectScopes[scope] {
			missing = append(missing, scope)
		}
	}
	if status.Pending {
		if status.Business {
			return "workspace access is active; run sync-access on the original device and project, then retry init", missing, nil
		}
		return "check pending access for this device and Agent in Hub", missing, nil
	}
	return "", missing, nil
}

func sameCheckout(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, aErr := filepath.Abs(a)
	b, bErr := filepath.Abs(b)
	if aErr != nil || bErr != nil {
		return false
	}
	if strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) {
		return true
	}
	// Windows may report the same checkout using a short or long path.
	left, lerr := os.Stat(a)
	right, rerr := os.Stat(b)
	return lerr == nil && rerr == nil && os.SameFile(left, right)
}

// activeCheckoutTicket fails closed when old work cannot be reconciled from
// Hub. A local completed record is not proof that relinking is safe.
func activeCheckoutTicket(dir, native, root string, oldProject uuid.UUID, rows []projectAccess, pinned uuid.UUID) (string, error) {
	states := []executionState{}
	roots := []string{dir}
	folder := productRoot(dir)
	entries, err := os.ReadDir(filepath.Join(folder, "devices"))
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	for _, entry := range entries {
		if _, err := uuid.Parse(entry.Name()); err == nil && entry.IsDir() {
			roots = append(roots, filepath.Join(folder, "devices", entry.Name()))
		}
	}
	for _, base := range roots {
		for _, slot := range []string{base, productJoin(base, "projects", oldProject.String())} {
			records, err := readExecutions(slot)
			if err != nil {
				return "", err
			}
			for _, state := range records {
				if state.Project == oldProject && sameCheckout(state.Checkout, root) {
					if state.TicketKey == "" {
						return "", invalid
					}
					states = append(states, state)
				}
			}
		}
	}
	if len(states) == 0 {
		return "", nil
	}
	route, err := initRoute(rows, oldProject, pinned)
	if err != nil {
		return "", err
	}
	p, err := profileFor(native, route)
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	for _, state := range states {
		if seen[state.TicketKey] {
			continue
		}
		seen[state.TicketKey] = true
		response, err := p.call("context", remote.Request{TicketKey: state.TicketKey})
		if err != nil {
			return "", fmt.Errorf("cannot verify %s before relinking: %w", state.TicketKey, err)
		}
		if response.State == "" || response.TicketKey != state.TicketKey || response.Device != route.Device {
			return "", invalid
		}
		if response.State == "in_progress" || response.State == "blocked" {
			return state.TicketKey, nil
		}
	}
	return "", nil
}

func initCommand(dir, native, cwd string, explicitDevice, explicitProject uuid.UUID, args []string, out io.Writer) error {
	var buf bytes.Buffer
	err := resolveInit(dir, native, cwd, explicitDevice, explicitProject, args, &buf, false)
	if buf.Len() == 0 {
		return err
	}
	var result initResult
	if json.Unmarshal(buf.Bytes(), &result) != nil {
		return invalid
	}
	result.Next = sessionCommand(native, result.Next)
	if err != nil {
		return failInit(out, result)
	}
	return writeInitResult(out, result)
}

func resolveInit(dir, native, cwd string, explicitDevice, explicitProject uuid.UUID, args []string, out io.Writer, discovery bool) error {
	options, err := parseInitArgs(args)
	if err != nil {
		return err
	}
	if options.Project != uuid.Nil {
		if explicitProject != uuid.Nil && explicitProject != options.Project {
			return invalid
		}
		explicitProject = options.Project
	}
	if options.ShowBinding {
		if explicitProject != uuid.Nil {
			return invalid
		}
		return showBinding(cwd, out)
	}
	base := dir
	if explicitDevice != uuid.Nil {
		dir = deviceDir(base, explicitDevice)
	}
	if native == "" {
		return failInit(out, initResult{
			Status: "no_session",
			Next:   "set WUMODE_SESSION_ID for this agent and rerun wumode init",
		})
	}
	if options.List {
		rows, failures, err := probeAccess(dir, native, explicitDevice)
		if err != nil {
			return failInit(out, initResult{Status: "denied", Next: "check the local device profile and rerun wumode init --list"})
		}
		if len(rows) == 0 {
			status := classifyNoAccess(failures)
			if status == "offline" {
				return failInit(out, initResult{Status: "offline", Next: "check Hub connectivity and rerun wumode init --list"})
			}
			return failInit(out, initResult{Status: "denied", Next: initDeniedNext(failures)})
		}
		return writeInitResult(out, initResult{
			Status:     "candidates",
			Candidates: collectInitCandidates(native, rows),
			Next:       "wumode init --project-id <uuid>",
		})
	}
	if cwd == "" {
		cwd, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	checkout, findErr := findCheckout(cwd)
	if findErr != nil && !errors.Is(findErr, errNoCheckout) {
		return failInit(out, initResult{
			Status: "invalid_config",
			Next:   "fix or remove .wumode/config.json and rerun wumode init",
		})
	}
	if findErr != nil {
		if explicitProject == uuid.Nil {
			return failInit(out, initResult{
				Status: "unbound",
				Next:   "work inside a Git checkout with origin, or run wumode init --project-id <uuid>",
			})
		}
		root, ok := findGitRoot(cwd)
		if !ok {
			root, err = filepath.Abs(cwd)
			if err != nil {
				return err
			}
		}
		info, statErr := os.Stat(root)
		if statErr != nil || !info.IsDir() {
			return invalid
		}
		checkout = checkoutFile{Root: root, WorkDir: cwd, Remote: checkoutRemote(root)}
	}

	if options.NonInteractive || options.Unlink || options.Expected != uuid.Nil {
		if !sameCheckout(checkout.Root, cwd) || !safeBindingRoot(cwd) || checkout.Path != "" && checkout.Path != projectConfigPath(checkout.Root) {
			return failInit(out, initResult{Status: "invalid_config", Next: "select the direct checkout root with a regular WuMode config"})
		}
	}
	configPath := projectConfigPath(checkout.Root)
	var existing *projectConfig
	var existingID uuid.UUID
	if info, statErr := os.Lstat(configPath); statErr == nil {
		if !info.Mode().IsRegular() {
			return failInit(out, initResult{Status: "invalid_config", Next: "replace .wumode/config.json with a regular file and rerun wumode init"})
		}
		config, readErr := readProjectConfig(configPath)
		if readErr != nil {
			return failInit(out, initResult{Status: "invalid_config", Next: "fix or remove .wumode/config.json and rerun wumode init"})
		}
		existing = &config
		existingID, _ = config.projectID()
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	if options.Unlink && existingID != explicitProject || options.Expected != uuid.Nil && options.Expected != existingID {
		return bindingChanged(out)
	}
	if existing != nil && explicitProject != uuid.Nil && (explicitProject != existingID || options.NonInteractive) && !options.Relink && !options.Unlink {
		return failInit(out, initResult{
			Status:    "binding_exists",
			ProjectID: existingID.String(),
			HubURL:    existing.HubURL,
			Next:      "wumode init --project-id " + explicitProject.String() + " --relink",
		})
	}

	rows, failures, err := probeAccess(dir, native, explicitDevice)
	if err != nil {
		return failInit(out, initResult{Status: "denied", Next: "check the local device profile and rerun wumode init"})
	}
	if options.Unlink {
		if err := guardCheckout(base, native, checkout.Root, *existing, rowsAtOrigin(rows, existing.HubURL), explicitDevice, out); err != nil {
			return err
		}
		if _, err := mutateProjectConfig(checkout.Root, *existing, true, existing, true); err != nil {
			if errors.Is(err, errBindingChanged) {
				return bindingChanged(out)
			}
			return failInit(out, initResult{Status: "write_failed", Next: "check config permissions and refresh the binding"})
		}
		return writeInitResult(out, initResult{Status: "unlinked", ProjectID: existing.ProjectID, HubURL: existing.HubURL, ConfigPath: configPath})
	}
	if len(rows) == 0 {
		status := classifyNoAccess(failures)
		if status == "offline" {
			return failInit(out, initResult{Status: "offline", Next: "check Hub connectivity and rerun wumode init"})
		}
		return failInit(out, initResult{Status: "denied", Next: initDeniedNext(failures)})
	}
	if existing != nil {
		origin := existing.HubURL
		if options.Origin != "" {
			origin = options.Origin
		}
		rows = rowsAtOrigin(rows, origin)
		if len(rows) == 0 {
			return failInit(out, initResult{Status: "denied", Next: "verify access or use init --relink --project-id ID --expected-project-id ID --origin URL for a verified migration"})
		}
	}

	var route projectAccess
	slug := ""
	if explicitProject == uuid.Nil {
		resolved, resolveErr := resolveCheckoutFromRows(dir, native, checkout, rows, resolveOptions{Pinned: explicitDevice, ReadOnly: true})
		if resolveErr != nil {
			var candidates []initCandidate
			if !discovery {
				candidates = collectInitCandidates(native, rows)
			}
			switch {
			case errors.Is(resolveErr, errOffline):
				return failInit(out, initResult{Status: "offline", Next: "check Hub connectivity and rerun wumode init"})
			case errors.Is(resolveErr, errAmbiguous):
				return failInit(out, initResult{Status: "ambiguous", Candidates: candidates, Next: "check Hub, workspace, project and device with wumode projects --access before selecting a route"})
			case errors.Is(resolveErr, errDenied):
				return failInit(out, initResult{Status: "denied", Next: "verify owner authorization in Hub"})
			case errors.Is(resolveErr, errUnresolved):
				return failInit(out, initResult{Status: "unbound", Candidates: candidates, Next: "wumode init --project-id <uuid>"})
			default:
				return failInit(out, initResult{Status: "invalid_config", Next: "check the project binding and Git origin, then rerun wumode init"})
			}
		}
		route, slug = resolved.Access, resolved.Checkout.Slug
		checkout = resolved.Checkout
	} else {
		route, err = initRoute(rows, explicitProject, explicitDevice)
		if err != nil {
			var candidates []initCandidate
			if !discovery {
				candidates = collectInitCandidates(native, rows)
			}
			if errors.Is(err, errAmbiguous) {
				return failInit(out, initResult{Status: "ambiguous", Candidates: candidates, Next: "check Hub, workspace, project and device with wumode projects --access before selecting a route"})
			}
			return failInit(out, initResult{Status: "denied", Next: "check this project and device with wumode projects --diagnostics"})
		}
		if existing != nil && existingID == explicitProject {
			slug = existing.Slug
		} else {
			slug = rememberedProjectSlug(dir, route.Origin, explicitProject)
		}
	}
	target := route.Project

	p, err := profileFor(native, route)
	if err != nil {
		return failInit(out, initResult{Status: "denied", Next: "check the local device profile and rerun wumode init"})
	}
	pendingNext, missing, err := initProfileStatus(p, route)
	if err != nil {
		if connectionFailed(err) {
			return failInit(out, initResult{Status: "offline", ProjectID: target.String(), HubURL: route.Origin, Next: "check Hub connectivity and rerun wumode init"})
		}
		status := "unavailable"
		if errors.Is(err, errCredentialInactive) {
			return failInit(out, initResult{Status: "denied", ProjectID: target.String(), HubURL: route.Origin, Next: "credential inactive; check expiry or revocation in Hub Access management"})
		}
		if strings.Contains(err.Error(), "HTTP 401") || strings.Contains(err.Error(), "HTTP 403") || strings.Contains(err.Error(), "HTTP 404") {
			status = "denied"
		}
		return failInit(out, initResult{Status: status, ProjectID: target.String(), HubURL: route.Origin, Next: "check this device's project authorization and rerun wumode init"})
	}
	if pendingNext != "" {
		return failInit(out, initResult{Status: "access_pending", ProjectID: target.String(), HubURL: route.Origin, Next: pendingNext})
	}
	if discovery {
		for _, scope := range missing {
			if scope == "read" {
				return failInit(out, initResult{Status: "denied", Next: "check project read access in Hub"})
			}
		}
		return writeInitResult(out, initResult{Status: "ready", ProjectID: target.String(), Next: "wumode next"})
	}
	if len(missing) != 0 {
		return failInit(out, initResult{Status: "missing_scopes", ProjectID: target.String(), HubURL: route.Origin, MissingScopes: missing, Next: "ask the Hub owner to check this device and agent in Access management, then rerun wumode init"})
	}

	if existing != nil && existingID != target {
		if err := guardCheckout(base, native, checkout.Root, *existing, rows, explicitDevice, out); err != nil {
			return err
		}
	}
	config := projectConfig{SchemaVersion: projectConfigSchemaVersion, HubURL: route.Origin, ProjectID: target.String(), Slug: slug}
	if options.Origin != "" && existing == nil {
		return bindingChanged(out)
	}
	if info, e := briefOverview(target, p.call); e == nil {
		if options.Origin != "" && existing.ProjectKey != "" && existing.ProjectKey != info.ProjectKey {
			return bindingChanged(out)
		}
		config.ProjectKey = info.ProjectKey
	} else if options.Origin != "" {
		return bindingChanged(out)
	} else if existing != nil && existingID == target {
		config.ProjectKey = existing.ProjectKey
	}
	replace := existing != nil
	_, err = mutateProjectConfig(checkout.Root, config, replace, existing, false)
	if errors.Is(err, errBindingChanged) {
		return bindingChanged(out)
	}
	if errors.Is(err, errProjectConfigExists) {
		return failInit(out, initResult{Status: "binding_exists", ProjectID: target.String(), HubURL: route.Origin, Next: "rerun wumode init with --relink after reviewing the existing binding"})
	}
	if err != nil {
		return failInit(out, initResult{Status: "write_failed", ProjectID: target.String(), HubURL: route.Origin, Next: "check .wumode permissions, then rerun wumode init"})
	}

	return writeInitResult(out, initResult{
		Status:     "ready",
		ProjectID:  target.String(),
		Slug:       slug,
		HubURL:     route.Origin,
		ConfigPath: configPath,
		Next:       "wumode next",
	})
}

func guardCheckout(dir, native, root string, existing projectConfig, rows []projectAccess, explicitDevice uuid.UUID, out io.Writer) error {
	existingID, _ := existing.projectID()
	blocked, checkErr := activeCheckoutTicket(dir, native, root, existingID, rows, explicitDevice)
	if checkErr != nil {
		return failInit(out, initResult{Status: "active_execution_unknown", ProjectID: existingID.String(), HubURL: existing.HubURL, Next: "check the old project's active execution, then rerun wumode init --relink"})
	}
	if blocked != "" {
		return failInit(out, initResult{Status: "active_execution", ProjectID: existingID.String(), HubURL: existing.HubURL, Next: "finish, cancel, or hand off " + blocked + " before relinking this checkout"})
	}
	return nil
}

func bindingChanged(out io.Writer) error {
	return failInit(out, initResult{Status: "binding_changed", Next: "refresh the binding and confirm the current target"})
}

func safeBindingRoot(root string) bool {
	// Inspect each component. EvalSymlinks can expand a Windows 8.3 name
	// even on a path with no reparse points.
	abs, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	for path := abs; ; path = filepath.Dir(path) {
		if unsafeBindingPath(path) {
			return false
		}
		if filepath.Dir(path) == path {
			break
		}
	}
	for _, path := range []string{filepath.Join(root, ".wumode"), projectConfigPath(root)} {
		if unsafeBindingPath(path) {
			return false
		}
	}
	info, err := os.Lstat(filepath.Join(root, ".wumode"))
	return os.IsNotExist(err) || err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

func showBinding(cwd string, out io.Writer) error {
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	checkout, err := findCheckout(cwd)
	if safeBindingRoot(cwd) {
		if errors.Is(err, errNoCheckout) {
			if root, ok := findGitRoot(cwd); !ok || sameCheckout(root, cwd) {
				return writeInitResult(out, initResult{Status: "unbound"})
			}
		}
		if err == nil && sameCheckout(cwd, checkout.Root) {
			if checkout.Path == "" {
				return writeInitResult(out, initResult{Status: "unbound"})
			}
			if checkout.Path == projectConfigPath(checkout.Root) {
				return writeInitResult(out, initResult{Status: "bound", ProjectID: checkout.ID.String(), HubURL: checkout.HubURL, ConfigPath: checkout.Path})
			}
		}
	}
	return failInit(out, initResult{Status: "invalid_config", Next: "select a direct checkout root with a regular WuMode config"})
}
