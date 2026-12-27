package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type deckStatus struct {
	Installation string `json:"installation"`
	Version      string `json:"registered_version,omitempty"`
	Process      string `json:"process"`
}

// hub products OLD NEW [memory|vault|cli] [--confirm]
// A partial retry can only follow the recorded source of this exact slot.
func productMove(base, dir, slot, native string, device uuid.UUID, project uuid.UUID, args []string, out io.Writer) error {
	apply := len(args) > 0 && args[len(args)-1] == "--confirm"
	if apply {
		args = args[:len(args)-1]
	}
	if len(args) < 2 || len(args) > 3 || !validOrigin(args[0]) || !validOrigin(args[1]) || args[0] == args[1] {
		return invalid
	}
	old, next := args[0], args[1]
	only := ""
	if len(args) == 3 {
		only = args[2]
		if only != "memory" && only != "vault" && only != "cli" {
			return invalid
		}
	}
	path := selectedProfilePath(slot, native)
	p, e := threadProfile(slot, native)
	if e != nil || p.Project != project || p.Anchor == nil || p.Anchor.Device == uuid.Nil || unsafeBindingPath(path) {
		return errTrust
	}
	if p.Origin != old && (p.Origin != next || p.PreviousOrigin != old) {
		return errChanged
	}
	if only != "" && only != "cli" && p.Origin != next {
		return errChanged
	}
	before, e := load(path)
	if e != nil || before.Token != p.Token || before.Origin != p.Origin || !reflect.DeepEqual(before.Anchor, p.Anchor) {
		return errChanged
	}
	target := p
	target.Origin = next
	c, e := verifyCandidate(target)
	if e != nil {
		return e
	}
	anchor, e := currentAnchor(target, device, c)
	if e != nil {
		return e
	}

	version := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		version = info.Main.Version
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				version = s.Value
			}
		}
	}
	states := map[string]string{"cli": "verified_preview", "deck": "refresh_required"}
	result := map[string]any{"project_id": project, "device_id": anchor.Device, "source": old, "target": next, "confirmed": apply, "products": states, "client_version": version, "deck_inventory": deckInventory(), "deck_next": "For Deck connections, confirm in Deck > Change Hub address. Verify projects --access-read-only and status for this project and device."}
	if p.Origin == next {
		states["cli"] = "unchanged"
	}
	// Keep the selected profile stable while updating its product slots.
	if apply {
		unlock, err := relocationLock(filepath.Dir(path), filepath.Base(path))
		if err != nil {
			return errChanged
		}
		defer unlock()
		current, err := load(path)
		if path != selectedProfilePath(slot, native) || unsafeBindingPath(path) || err != nil || !reflect.DeepEqual(current, before) {
			return errChanged
		}
		if before.Origin != next {
			before.PreviousOrigin = old
			before.Origin = next
			if err := save(path, before); err != nil {
				return errChanged
			}
			check, err := load(path)
			if err != nil || !reflect.DeepEqual(check, before) {
				return errChanged
			}
			states["cli"] = "applied"
		}
	}
	for _, name := range []string{"memory", "vault"} {
		if only != "" && only != name {
			states[name] = "not_selected"
			continue
		}
		states[name] = moveProduct(c, base, dir, name, old, target, device != uuid.Nil, apply)
	}
	return json.NewEncoder(out).Encode(result)
}

func moveProduct(c *http.Client, base, dir, name, old string, target profile, separate, apply bool) string {
	id := target.Anchor.Device.String()
	project := target.Project
	scope := "memory:read"
	file := project.String() + ".dpapi"
	var alias string
	if name == "vault" {
		project = uuid.Nil
		scope = "vault:manage"
		file = id + ".dpapi"
		alias = legacyJoin(base, "products", "vault", file)
		if separate {
			alias = legacyJoin(base, "devices", id, legacyFolder, "products", "vault", file)
		}
	}
	selected := func() string { return existingJoin(dir, "products", name, file) }
	path := selected()
	if _, e := os.Lstat(path); os.IsNotExist(e) {
		return "not_configured"
	}
	if !safeProductPath(base, path) {
		return "unsafe_path"
	}
	p, e := load(path)
	if e != nil || p.Native != id || p.Project != project || p.Token == "" || !bytes.Equal(p.Roots, target.Roots) {
		return "incompatible_profile"
	}
	if p.Origin != old && p.Origin != target.Origin {
		return "different_binding"
	}
	after := p
	after.Origin = target.Origin
	// Never overwrite an independent compatibility profile, even on retry.
	var linked os.FileInfo
	if alias != "" && alias != path {
		info, err := os.Lstat(alias)
		if !os.IsNotExist(err) {
			if err != nil || !safeProductPath(base, alias) {
				return "compatibility_conflict"
			}
			other, err := load(alias)
			if err != nil || other.Origin != old && other.Origin != after.Origin {
				return "compatibility_conflict"
			}
			other.Origin = after.Origin
			if !reflect.DeepEqual(other, after) {
				return "compatibility_conflict"
			}
			linked = info
		}
	}
	body, _ := json.Marshal(map[string]string{"Device": id, "Project": target.Project.String()})
	data, err := after.memoryFetch(c, remote.Prefix+name+"-check", body)
	if errors.Is(err, memoryDenied) {
		return "unauthorized"
	}
	var check struct{ Scope string }
	if err != nil || json.Unmarshal(data, &check) != nil || check.Scope != scope {
		return "verification_unavailable"
	}
	if !apply {
		return "verified_preview"
	}
	unlock, err := relocationLock(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return "busy"
	}
	defer unlock()
	current, err := load(path)
	if path != selected() || !safeProductPath(base, path) || err != nil || !reflect.DeepEqual(current, p) {
		return "concurrent_change"
	}
	state := "unchanged"
	if p.Origin != after.Origin {
		if save(path, after) != nil {
			return "write_failed"
		}
		state = "applied"
	}
	current, err = load(path)
	if err != nil || !reflect.DeepEqual(current, after) {
		return "verify_disk"
	}
	if linked != nil {
		src, err := os.Lstat(path)
		if err != nil {
			return "verify_disk"
		}
		if !os.SameFile(src, linked) {
			if !refreshProductAlias(base, path, alias, linked) {
				return "retry_compatibility"
			}
			state = "applied"
		}
	}
	return state
}

func safeProductPath(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	for cur := path; cur != base; cur = filepath.Dir(cur) {
		if unsafeBindingPath(cur) || filepath.Dir(cur) == cur {
			return false
		}
	}
	return true
}

func refreshProductAlias(base, path, alias string, before os.FileInfo) bool {
	if !safeProductPath(base, alias) {
		return false
	}
	tmp := alias + "." + uuid.NewString()
	if os.Link(path, tmp) != nil {
		return false
	}
	defer os.Remove(tmp)
	now, err := os.Lstat(alias)
	if err != nil || !os.SameFile(now, before) || os.Rename(tmp, alias) != nil {
		return false
	}
	src, err := os.Stat(path)
	dst, e := os.Stat(alias)
	return err == nil && e == nil && os.SameFile(src, dst)
}
