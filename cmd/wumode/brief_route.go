package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var briefKey = regexp.MustCompile("^[A-Z][A-Z0-9]{1,15}$")

type briefProject struct {
	ID               uuid.UUID
	Name, ProjectKey string
}

func briefOverview(id uuid.UUID, call packCall) (briefProject, error) {
	var info briefProject
	r, err := call("overview", remote.Request{})
	if err != nil {
		return info, err
	}
	if json.Unmarshal(r.Context, &info) != nil || info.ID != id || !briefKey.MatchString(info.ProjectKey) {
		return briefProject{}, errUnresolved
	}
	return info, nil
}
func matchesBriefSlug(slug, name string) bool { return slug == name || slug == "wumode-"+name }

// Resolve an explicit name only from known bindings. Never probe arbitrary hosts.
func briefCheckout(c checkoutFile, name string, bindings []slugBinding) (checkoutFile, error) {
	if name != "" && !validSlug(name) {
		return checkoutFile{}, invalid
	}
	if name != "" && !matchesBriefSlug(c.Slug, name) {
		c = checkoutFile{}
	}
	// An explicit checkout origin scopes the local slug index.
	pinnedOrigin := c.HubURL
	for _, b := range bindings {
		if pinnedOrigin != "" && b.Origin != pinnedOrigin {
			continue
		}
		if b.Project == uuid.Nil || (name != "" && !matchesBriefSlug(b.Slug, name)) || (name == "" && (c.Slug == "" || c.Slug != b.Slug)) {
			continue
		}
		if c.ID != uuid.Nil && c.ID != b.Project || c.HubURL != "" && c.HubURL != b.Origin {
			return checkoutFile{}, errAmbiguous
		}
		c.ID, c.Slug, c.HubURL = b.Project, b.Slug, b.Origin
	}
	if c.ID == uuid.Nil && c.Slug == "" && c.Remote == "" {
		return c, errUnresolved
	}
	return c, nil
}
func briefRoute(dir, native, name string) (profile, projectAccess, error) {
	var p profile
	var route projectAccess
	c, err := findCheckout("")
	if err != nil && !(name != "" && errors.Is(err, errNoCheckout)) {
		return p, route, fmt.Errorf("checkout: %w", err)
	}
	if filepath.Base(c.Path) == "config.json" && (name == "" || matchesBriefSlug(c.Slug, name)) {
		y, e := readProjectYAML(filepath.Join(c.Root, ".wumode", "project.yaml"))
		if e != nil && !os.IsNotExist(e) {
			return p, route, e
		}
		if y.ID != uuid.Nil && y.ID != c.ID || y.Slug != "" && c.Slug != "" && y.Slug != c.Slug || y.ProjectKey != "" && c.ProjectKey != "" && y.ProjectKey != c.ProjectKey {
			return p, route, errAmbiguous
		}
		if c.ProjectKey == "" {
			c.ProjectKey = y.ProjectKey
		}
	}
	c, err = briefCheckout(c, strings.ToLower(name), loadSlugMap(dir))
	if err != nil {
		return p, route, fmt.Errorf("binding: %w", err)
	}
	rows, fail, err := probeSelection(dir, native, uuid.Nil, &c)
	if err != nil {
		return p, route, fmt.Errorf("probe: %w", err)
	}
	if len(rows) == 0 && classifyNoAccess(fail) == "offline" {
		return p, route, errOffline
	}
	if len(rows) == 0 {
		return p, route, fmt.Errorf("check .wumode/config.json origin and device access: %w", errDenied)
	}
	opts := resolveOptions{ReadOnly: true}
	if e, ok := checkoutExecution(dir, native); ok && e.Project == c.ID {
		opts.Pinned = e.Device
	}
	rows, err = briefDevices(rows, c, opts.Pinned)
	if err != nil {
		return p, route, fmt.Errorf("resolve: %w", err)
	}
	resolved, err := resolveCheckoutFromRows(dir, native, c, rows, opts)
	if err != nil {
		return p, route, fmt.Errorf("profile: %w", err)
	}
	route = resolved.Access
	p, err = profileFor(native, route)
	if err != nil {
		return p, route, fmt.Errorf("overview: %w", err)
	}
	info, err := briefOverview(p.Project, p.call)
	if err != nil {
		return p, route, err
	}
	if c.ProjectKey != "" && c.ProjectKey != info.ProjectKey {
		return profile{}, projectAccess{}, errAmbiguous
	}
	return p, route, nil
}

func briefDevices(rows []projectAccess, c checkoutFile, pin uuid.UUID) ([]projectAccess, error) {
	if c.ID == uuid.Nil {
		return rows, nil
	}
	var defaults, all []projectAccess
	var origin string
	for _, r := range rows {
		if r.Project != c.ID || c.HubURL != "" && c.HubURL != r.Origin {
			continue
		}
		if origin != "" && origin != r.Origin {
			return nil, errAmbiguous
		}
		origin = r.Origin
		all = append(all, r)
		if !r.Explicit && r.Unified {
			defaults = append(defaults, r)
		}
	}
	if pin == uuid.Nil && len(defaults) > 0 {
		return defaults, nil
	}
	return all, nil
}
