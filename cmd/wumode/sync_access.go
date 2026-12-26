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

func (p profile) createdProject(dir string, device, id uuid.UUID) projectPickup {
	result := projectPickup{id, "unverified", "Check projects --access and the new project ID. Do not repeat creation."}
	status, err := p.call("status", remote.Request{})
	if err != nil {
		result.Status = capabilityProblem(err)
		return result
	}
	var source pickupStatus
	if json.Unmarshal(status.Context, &source) != nil || source.Project != p.Project || source.Workspace == uuid.Nil || device != uuid.Nil && device != status.Device {
		return result
	}
	if !source.Business {
		result.Status = "check_grant"
		return result
	}
	if source.Pending {
		if err := p.syncAccess(dir, status.Device, io.Discard); err != nil {
			if cause := capabilityProblem(err); cause == "credential_inactive" || cause == "unauthorized" || cause == "target_mismatch" {
				result.Status = cause
				result.Next = "Stop and check the original authorization and target. Do not retry under another identity."
				return result
			}
			result.Status = "pending"
			result.Next = "Recheck status and sync-access on the original project. Do not repeat creation."
			return result
		}
	}
	target, err := threadProfile(existingJoin(dir, "projects", id.String()), p.Native)
	if err != nil || target.Origin != p.Origin || target.Project != id {
		return result
	}
	if err := target.verifyPickup(status.Device, source.Workspace); err != nil {
		result.Status = capabilityProblem(err)
		return result
	}
	result.Status = "verified"
	result.Next = "Use the new project ID explicitly and check capabilities before writing."
	return result
}

func (p profile) verifyPickup(device, workspace uuid.UUID) error {
	status, err := p.call("status", remote.Request{})
	if err != nil {
		return err
	}
	var info pickupStatus
	if json.Unmarshal(status.Context, &info) != nil || !info.Business || !info.Unified || info.Project != p.Project || info.Workspace != workspace || status.Device != device {
		return invalid
	}
	return nil
}

// Only the explicitly selected live credential may receive new project slots.
func (p profile) syncAccess(dir string, device uuid.UUID, out io.Writer) error {
	status, err := p.call("status", remote.Request{})
	if err != nil {
		return err
	}
	var info pickupStatus
	if json.Unmarshal(status.Context, &info) != nil || info.Project != p.Project || !info.Unified || !status.CodexDevice || status.Device == uuid.Nil || device != uuid.Nil && device != status.Device {
		return invalid
	}
	device = status.Device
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
		if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(b) != nil || b.Device != device {
			if reliable {
				return errors.New("incomplete sync response; recheck live status and repeat sync-access on this device and project")
			}
			return invalid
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
			if err := candidate.verifyPickup(device, info.Workspace); err != nil {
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
			if err := saved.verifyPickup(device, info.Workspace); err != nil {
				return err
			}
		}
		if err := exchange(b.Receipt, &bundle{}); err != nil {
			return err
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"device_id": device, "projects": len(b.Hub), "memory": len(b.Memory), "vault": b.Vault != ""})
}
