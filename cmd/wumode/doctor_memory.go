package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// Repair only a lagging product slot after an already confirmed Hub move.
// Never discover a new address, mint a grant or save a credential in the run.
type memoryReconnect struct{ doctorTarget }

func (d memoryReconnect) path() string {
	return existingJoin(d.dir, "products", "memory", d.scope.Project.String()+".dpapi")
}
func (d memoryReconnect) hub() (profile, error) {
	slot := existingJoin(d.dir, "projects", d.scope.Project.String())
	if _, err := os.Stat(slot); os.IsNotExist(err) {
		slot = d.dir
	}
	p, err := threadProfile(slot, d.native)
	if err != nil || p.Project != d.scope.Project || p.Anchor == nil || p.Anchor.Device == uuid.Nil || !validOrigin(p.PreviousOrigin) || p.Origin == p.PreviousOrigin || !safeProductPath(d.base, d.path()) {
		return profile{}, errTrust
	}
	return p, nil
}
func bindingVersion(hub, product profile) string {
	data, _ := json.Marshal([]profile{hub, product})
	defer clear(data)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func (d memoryReconnect) Plan(o doctorObservation) (repairPlan, error) {
	hub, err := d.hub()
	if err != nil || o.Code != "BINDING_MOVED" || hub.Anchor.Device != o.Scope.Device || hub.Anchor.Workspace != o.Workspace {
		return repairPlan{}, invalid
	}
	m, err := load(d.path())
	if err != nil || m.Origin != hub.PreviousOrigin || m.Native != hub.Anchor.Device.String() {
		return repairPlan{}, invalid
	}
	p := repairPlan{Resource: "memory", Before: bindingVersion(hub, m)}
	m.Origin = hub.Origin
	if hub.memoryIdentity(m) != nil {
		return repairPlan{}, invalid
	}
	p.Expected = bindingVersion(hub, m)
	return p, nil
}
func (d memoryReconnect) Version(p repairPlan) (string, error) {
	hub, err := d.hub()
	if err != nil {
		return "", err
	}
	m, err := load(d.path())
	if err != nil {
		return "", err
	}
	return bindingVersion(hub, m), nil
}
func (d memoryReconnect) Allowed(p repairPlan) bool {
	h, err := d.hub()
	if err != nil {
		return false
	}
	c, err := verifyCandidate(h)
	if err != nil {
		return false
	}
	defer c.CloseIdleConnections()
	if _, err = currentAnchor(h, d.scope.Device, c); err != nil {
		return false
	}
	return moveProduct(c, d.base, d.dir, "memory", h.PreviousOrigin, h, d.scope.Device != uuid.Nil, false) == "verified_preview"
}
func (d memoryReconnect) Apply(p repairPlan, key uuid.UUID) error {
	h, err := d.hub()
	if err != nil {
		return err
	}
	c, err := verifyCandidate(h)
	if err != nil {
		return err
	}
	defer c.CloseIdleConnections()
	if _, err = currentAnchor(h, d.scope.Device, c); err != nil {
		return err
	}
	v, err := d.Version(p)
	if err != nil || v != p.Before {
		return modified
	}
	if moveProduct(c, d.base, d.dir, "memory", h.PreviousOrigin, h, d.scope.Device != uuid.Nil, true) != "applied" {
		return modified
	}
	return nil
}
func (d memoryReconnect) Restore(p repairPlan) error {
	path := d.path()
	unlock, err := relocationLock(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return err
	}
	defer unlock()
	h, err := d.hub()
	if err != nil {
		return err
	}
	m, err := load(path)
	if err != nil || path != d.path() || bindingVersion(h, m) != p.Expected {
		return modified
	}
	m.Origin = h.PreviousOrigin
	if bindingVersion(h, m) != p.Before {
		return modified
	}
	return save(path, m)
}
