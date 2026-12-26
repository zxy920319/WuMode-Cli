package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type pickupStatus struct {
	CapabilityVersion int `json:"capabilities_version"`

	Project   uuid.UUID `json:"project_id"`
	Workspace uuid.UUID `json:"workspace_id"`
	Unified   bool      `json:"unified_device"`
	Business  bool      `json:"business_access"`
	Pending   bool      `json:"access_pending"`
	Version   int       `json:"access_receipt_version"`
}
type projectPickup struct {
	Project uuid.UUID `json:"project_id"`
	Status  string    `json:"status"`
	Next    string    `json:"next"`
}

// Keep the original payload, request key and session for a single
// reconciliation attempt. Never manufacture a replacement project ID.
func (p profile) createWithRecovery(in remote.Request, device uuid.UUID) (remote.Response, error) {
	before, info, err := p.pickupStatus(device)
	if err != nil {
		return remote.Response{}, err
	}
	result, err := p.call("manage", in)
	if errors.Is(err, errCoreConnection) && in.Key != uuid.Nil && in.Object != uuid.Nil {
		live, current, checkErr := p.pickupStatus(before.Device)
		if checkErr != nil {
			return remote.Response{}, checkErr
		}
		if live.Session != before.Session || current.Workspace != info.Workspace || current.Business != info.Business {
			return remote.Response{}, capabilityError("target_mismatch")
		}
		result, err = p.call("manage", in)
	}
	if err == nil && (result.Device != before.Device || result.Session != before.Session) {
		return remote.Response{}, capabilityError("target_mismatch")
	}
	return result, err
}

func (p profile) pickupStatus(device uuid.UUID) (remote.Response, pickupStatus, error) {
	live, err := p.call("status", remote.Request{})
	var info pickupStatus
	if err != nil {
		return live, info, err
	}
	if json.Unmarshal(live.Context, &info) != nil || info.Project != p.Project || device != uuid.Nil && live.Device != device || info.Business && info.Workspace == uuid.Nil {
		return live, info, capabilityError("target_mismatch")
	}
	return live, info, nil
}

func (p profile) pickupActor(live remote.Response, info pickupStatus) (uuid.UUID, error) {
	if !info.Business || !info.Unified || !live.CodexDevice {
		return uuid.Nil, capabilityError("unauthorized")
	}
	if info.CapabilityVersion != 1 {
		return uuid.Nil, capabilityError("unsupported")
	}
	catalog, err := p.readCatalog(live, info.Workspace)
	if err != nil {
		return uuid.Nil, err
	}
	op, ok := catalog.Operations["board.overview"]
	if !ok || op.Target != "project" || op.Status == "unsupported" {
		return uuid.Nil, capabilityError("unsupported")
	}
	if op.Status != "available" {
		return uuid.Nil, capabilityError("unauthorized")
	}
	return catalog.Actor, nil
}

func (p profile) createdProject(dir string, created remote.Response, id uuid.UUID) projectPickup {
	result := projectPickup{id, "unverified", "Check the original connection and project ID. Do not repeat creation."}
	fail := func(err error) projectPickup {
		result.Status = capabilityProblem(err)
		switch result.Status {
		case "credential_inactive", "unauthorized", "target_mismatch":
			result.Next = "Stop and check the original authorization and target. Do not retry under another identity."
		case "unsupported":
			result.Next = "Check the Hub capabilities version. Do not repeat creation."
		}
		return result
	}
	live, source, err := p.pickupStatus(created.Device)
	if err != nil {
		return fail(err)
	}
	if live.Session != created.Session {
		return fail(capabilityError("target_mismatch"))
	}
	if !source.Business {
		result.Status = "check_grant"
		return result
	}
	actor, err := p.pickupActor(live, source)
	if err != nil {
		return fail(err)
	}
	if source.Pending {
		if err = p.receiveAccess(dir, live, source, actor, io.Discard); err != nil {
			switch capabilityProblem(err) {
			case "unauthorized", "credential_inactive", "target_mismatch", "unsupported":
				return fail(err)
			}
			// An ACK can commit before its reply is lost. Consult the same
			// source before advising another exchange.
			check, latest, e := p.pickupStatus(live.Device)
			if e != nil {
				return fail(e)
			}
			if check.Session != live.Session || latest.Workspace != source.Workspace || !latest.Business {
				return fail(capabilityError("target_mismatch"))
			}
			if latest.Pending {
				result.Status = "pending"
				result.Next = "Recheck status and sync-access on the original project. Do not repeat creation."
				return result
			}
		}
	}
	target, err := threadProfile(existingJoin(dir, "projects", id.String()), p.Native)
	if err != nil {
		return result
	}
	if target.Origin != p.Origin || target.Project != id {
		return fail(capabilityError("target_mismatch"))
	}
	if err = target.verifyPickup(live.Device, source.Workspace, actor); err != nil {
		return fail(err)
	}
	result.Status = "verified"
	result.Next = "Use the new project ID explicitly and check the intended operation before writing."
	return result
}

func (p profile) verifyPickup(device, workspace, actor uuid.UUID) error {
	live, info, err := p.pickupStatus(device)
	if err != nil {
		return err
	}
	if info.Workspace != workspace {
		return capabilityError("target_mismatch")
	}
	got, err := p.pickupActor(live, info)
	if err != nil {
		return err
	}
	if got != actor {
		return capabilityError("target_mismatch")
	}
	return nil
}

// Only the explicitly selected live credential may receive new project slots.
func (p profile) syncAccess(dir string, device uuid.UUID, out io.Writer) error {
	live, info, err := p.pickupStatus(device)
	if err != nil {
		return err
	}
	if !info.Unified || !live.CodexDevice {
		return invalid
	}
	if !info.Pending {
		return writePickupCounts(out, live.Device, bundle{})
	}
	var actor uuid.UUID
	if info.Business {
		actor, err = p.pickupActor(live, info)
		if err != nil {
			return err
		}
	}
	return p.receiveAccess(dir, live, info, actor, out)
}

func (p profile) receiveAccess(dir string, live remote.Response, info pickupStatus, actor uuid.UUID, out io.Writer) error {
	device := live.Device
	if info.Business && info.Version != 1 {
		return capabilityError("unsupported")
	}
	client, err := p.httpsClient()
	if err != nil {
		return err
	}
	reliable := info.Business && info.Version == 1
	if reliable && info.Workspace == uuid.Nil {
		return invalid
	}
	exchange := func(ack uuid.UUID, b *bundle) error {
		data := map[string]any{"Device": device, "Project": p.Project}
		if reliable {
			data["ReceiptVersion"] = 1
			data["Native"] = p.Native
			if ack != uuid.Nil {
				data["Acknowledge"] = ack
			}
		}
		body, _ := json.Marshal(data)
		req, err := http.NewRequest("POST", p.Origin+remote.Prefix+"sync-access", bytes.NewReader(body))
		if err != nil {
			return invalid
		}
		req.Header.Set("Authorization", "Bearer "+p.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", p.Origin)
		setVersionHeader(req.Header, remote.Version)
		res, err := client.Do(req)
		if err != nil {
			if reliable {
				return errors.New("sync interrupted; recheck live status and repeat sync-access on this device and project")
			}
			return errors.New("sync interrupted; check Hub access history before retrying")
		}
		defer res.Body.Close()
		if protocolVersion(res.Header) != remote.Version {
			return invalid
		}
		if res.StatusCode != 200 {
			return coreHTTPError(res.StatusCode)
		}
		if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(b) != nil {
			if reliable {
				return errors.New("incomplete sync response; recheck live status and repeat sync-access on this device and project")
			}
			return invalid
		}
		if b.Device != device {
			return capabilityError("target_mismatch")
		}
		return nil
	}
	var b bundle
	if err := exchange(uuid.Nil, &b); err != nil {
		return err
	}
	if reliable && b.Receipt == uuid.Nil && (len(b.Hub) > 0 || len(b.Memory) > 0 || b.Vault != "") {
		return invalid
	}
	root := productRoot(dir)
	for id, secret := range b.Hub {
		if id == uuid.Nil || secret == "" || id == p.Project {
			return invalid
		}
		slot := existingJoin(dir, "projects", id.String())
		path := writeDevicePath(filepath.Join(root, "projects", id.String()))
		if reliable {
			candidate := profile{Origin: p.Origin, Project: id, Token: secret, Native: p.Native, Roots: p.Roots}
			if err := candidate.verifyPickup(device, info.Workspace, actor); err != nil {
				return err
			}
		}
		if _, err := os.Stat(devicePath(slot)); !os.IsNotExist(err) {
			old, err := load(devicePath(slot))
			if err != nil || old.Origin != p.Origin || old.Project != id {
				return invalid
			}
			if reliable && old.Token == secret {
				continue
			}
			old.Native = p.Native
			if _, e := old.call("status", remote.Request{}); !errors.Is(e, coreHTTPError(401)) && e != coreHTTPError(403) {
				return errors.New("existing project slot preserved; check Hub grants")
			}
		}
		if err := save(path, profile{Origin: p.Origin, Project: id, Token: secret, Roots: p.Roots}); err != nil {
			return err
		}
	}
	for id, secret := range b.Memory {
		if id == uuid.Nil || secret == "" || id != p.Project && b.Hub[id] == "" {
			return invalid
		}
		path := filepath.Join(root, "products", "memory", id.String()+".dpapi")
		previous := existingJoin(dir, "products", "memory", id.String()+".dpapi")
		if _, e := os.Lstat(previous); !os.IsNotExist(e) {
			if old, e := load(previous); e != nil || old.Native != device.String() || old.Origin != p.Origin || old.Project != id {
				return invalid
			}
		}
		if err := save(path, profile{Origin: p.Origin, Project: id, Token: secret, Native: device.String(), Roots: p.Roots}); err != nil {
			return err
		}
	}
	if b.Vault != "" {
		if err := save(filepath.Join(root, "products", "vault", device.String()+".dpapi"), profile{Origin: p.Origin, Token: b.Vault, Native: device.String(), Roots: p.Roots}); err != nil {
			return err
		}
	}
	if reliable && b.Receipt != uuid.Nil {
		// A crash before acknowledgment can replay this exact receipt. Check
		// the route a subsequent command will actually select before ACK.
		for id, secret := range b.Hub {
			saved, err := threadProfile(existingJoin(dir, "projects", id.String()), p.Native)
			if err != nil || saved.Project != id || saved.Origin != p.Origin || saved.Token != secret {
				return errors.New("pickup profile conflict; existing profile preserved")
			}
			if err := saved.verifyPickup(device, info.Workspace, actor); err != nil {
				return err
			}
		}
		if err := exchange(b.Receipt, &bundle{}); err != nil {
			return err
		}
	}
	return writePickupCounts(out, device, b)
}

func writePickupCounts(out io.Writer, device uuid.UUID, b bundle) error {
	return json.NewEncoder(out).Encode(map[string]any{"device_id": device, "projects": len(b.Hub), "memory": len(b.Memory), "vault": b.Vault != ""})
}
