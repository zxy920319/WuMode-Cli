package main

import (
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

// Only known server codes may reach the terminal. Prompts and local file
// names must never leak through reflected errors.
func vaultProblem(code int, body io.Reader) error {
	var problem struct {
		Code string `json:"machine_code"`
	}
	_ = json.NewDecoder(io.LimitReader(body, 4096)).Decode(&problem)
	advice := map[string]string{
		"unsupported_action":    "only the read operation and pause, resume or stop controls are supported",
		"target_mismatch":       "check the selected device and project",
		"not_connected":         "check vault hub_status and the local Hub binding",
		"device_offline":        "start Vault and verify its next heartbeat",
		"disconnected":          "connection revoked; do not retry under another identity",
		"resource_unavailable":  "check the selected project, Codex, local directory and supported text file in Vault",
		"existing_registration": "reuse this device and check vault hub_status",
	}
	if message, ok := advice[problem.Code]; ok {
		return fmt.Errorf("%w: %s: %s", coreHTTPError(code), problem.Code, message)
	}
	switch code {
	case 401, 403:
		return fmt.Errorf("%w: Vault access denied; stop and check this device's live status", coreHTTPError(code))
	case 409:
		return fmt.Errorf("%w: check Vault history and reconcile the original request_id before retrying", coreHTTPError(code))
	}
	return coreHTTPError(code)
}

func vaultRequest(args []string, stdin io.Reader) (remote.Request, error) {
	var in remote.Request
	if len(args) == 0 {
		return in, invalid
	}
	switch args[0] {
	case "status", "prepare":
		if len(args) != 1 {
			return in, invalid
		}
		in.Kind = "vault_status"
	case "history":
		if len(args) < 2 || len(args) > 3 {
			return in, invalid
		}
		var err error
		in.Ticket, err = uuid.Parse(args[1])
		if err != nil || in.Ticket == uuid.Nil {
			return in, invalid
		}
		if len(args) == 3 {
			in.Object, err = uuid.Parse(args[2])
			if err != nil || in.Object == uuid.Nil {
				return in, invalid
			}
		}
		in.Kind = "vault_history"
	case "dispatch", "control":
		if len(args) != 1 || stdin == nil {
			return in, invalid
		}
		var data struct {
			Key       uuid.UUID       `json:"request_id"`
			Execution uuid.UUID       `json:"object_id"`
			Ticket    uuid.UUID       `json:"ticket_id"`
			Task      json.RawMessage `json:"task"`
			Source    string          `json:"source"`
		}
		raw, err := io.ReadAll(io.LimitReader(stdin, 16385))
		if err != nil || len(raw) > 16384 {
			return in, invalid
		}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if dec.Decode(&data) != nil || dec.Decode(new(any)) != io.EOF || data.Key == uuid.Nil || data.Execution == uuid.Nil {
			return in, invalid
		}
		in.Key, in.Object, in.Ticket, in.Task, in.Source = data.Key, data.Execution, data.Ticket, data.Task, data.Source
		if args[0] == "dispatch" {
			if in.Ticket == uuid.Nil || len(in.Task) == 0 || in.Source != "" {
				return in, invalid
			}
		} else if len(in.Task) != 0 || in.Source != "stop" && in.Source != "pause" && in.Source != "resume" {
			return in, invalid
		}
		in.Kind = "vault_" + args[0]
	default:
		return in, invalid
	}
	return in, nil
}

func (p profile) vaultCommand(base, dir string, device uuid.UUID, args []string, stdin io.Reader, out io.Writer) error {
	in, err := vaultRequest(args, stdin)
	if err != nil {
		return err
	}
	state, err := p.call("status", remote.Request{})
	if err != nil {
		return err
	}
	var info struct {
		Project  uuid.UUID `json:"project_id"`
		Business bool      `json:"business_access"`
		Unified  bool      `json:"unified_device"`
	}
	if json.Unmarshal(state.Context, &info) != nil || info.Project != p.Project || device != uuid.Nil && device != state.Device {
		return invalid
	}
	reply, err := p.call("manage", in)
	if err != nil {
		return err
	}
	if reply.Device != state.Device || reply.Session != state.Session {
		return invalid
	}
	if args[0] != "prepare" {
		return json.NewEncoder(out).Encode(reply)
	}
	if !info.Business || !info.Unified {
		return errors.New("check business access on this registration; no product profile changed")
	}
	var report struct {
		Project  uuid.UUID `json:"project_id"`
		Business bool      `json:"business_access"`
		Devices  []struct {
			Device       uuid.UUID
			Revoked      bool
			Availability string
		}
	}
	if json.Unmarshal(reply.Context, &report) != nil || !report.Business || report.Project != p.Project {
		return invalid
	}
	for _, candidate := range report.Devices {
		if candidate.Device != state.Device {
			continue
		}
		if candidate.Revoked {
			return errors.New("Vault connection revoked; no product profile changed")
		}
		if err := p.prepareVault(base, dir, state.Device, device != uuid.Nil); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"device_id": state.Device, "project_id": p.Project, "profile": "ready", "availability": candidate.Availability, "next": "Check vault hub_status. Select a local directory in Vault."})
	}
	return errors.New("Vault product unavailable; check status and existing project pickup")
}

// Vault 0.0.8 reads the Witchup product slot. Expose only the same DPAPI
// file to it. Never copy a Hub credential or replace an existing binding.
func (p profile) prepareVault(base, dir string, device uuid.UUID, separate bool) error {
	name := device.String() + ".dpapi"
	src := existingJoin(dir, "products", "vault", name)
	dst := legacyJoin(base, "products", "vault", name)
	if separate {
		dst = legacyJoin(base, "devices", device.String(), legacyFolder, "products", "vault", name)
	}
	product, err := load(src)
	if err != nil || product.Native != device.String() || product.Project != uuid.Nil || product.Origin != p.Origin || len(product.Token) != 43 {
		return errors.New("Vault product profile unavailable on this device")
	}
	if len(product.Roots) > 0 {
		return errors.New("installed Vault requires system-trusted HTTPS; profile unchanged")
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return invalid
	}
	defer root.Close()
	from, err := filepath.Rel(base, src)
	if err != nil || !filepath.IsLocal(from) {
		return invalid
	}
	to, err := filepath.Rel(base, dst)
	if err != nil || !filepath.IsLocal(to) {
		return invalid
	}
	source, err := root.Lstat(from)
	if err != nil || !source.Mode().IsRegular() {
		return invalid
	}
	if old, err := root.Lstat(to); !os.IsNotExist(err) {
		if err == nil && old.Mode().IsRegular() && os.SameFile(source, old) {
			return nil
		}
		return errors.New("existing Vault profile preserved; verify the installed device and Hub")
	}
	if err := root.MkdirAll(filepath.Dir(to), 0700); err != nil {
		return invalid
	}
	if err := root.Link(from, to); err != nil {
		return errors.New("cannot link the protected Vault profile; existing configuration preserved")
	}
	return nil
}
