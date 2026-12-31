package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var deckUnavailable = errors.New("deck_unavailable: check the registered Deck build and close competing hosts")
var deckOld = errors.New("unsupported: this operation needs a compatible Deck")

type deckFailure string

func (e deckFailure) Error() string { return "deck_" + string(e) }

var deckActions = map[string]string{
	"agent status": "repair_agent", "agent select": "repair_select",
	"storage verify": "storage_verify", "cleanup cache": "cleanup_cache", "cleanup cache-apply": "cleanup_cache_apply", "cleanup holds": "cleanup_holds", "cleanup hold": "cleanup_hold", "cleanup restore": "cleanup_restore",
	"status": "status", "capabilities": "capabilities", "workspace": "workspace_trees", "workspace trees": "workspace_trees", "workspace sessions": "workspace_sessions", "workspace hub": "workspace_hub",
	"usage": "usage", "task context": "task_context", "task binding": "workspace_access", "task instances": "instances",
	"storage status": "storage_status", "storage snapshots": "storage_snapshots", "storage roots": "storage_roots", "storage scan": "storage_scan", "storage space": "storage_space", "storage duplicates": "storage_duplicates",
	"resources processes": "resources_processes", "resources docker": "resources_docker", "resources models": "resources_models",
	"resources stop": "resources_stop", "resources resident": "resources_resident", "resources unload": "resources_unload",
	"resources provider": "resources_provider", "resources check": "resources_check", "resources configure": "resources_configure",
}

type processSelection struct {
	PID   uint32 `json:"pid"`
	Birth string `json:"birth"`
}
type residentSelection struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	Size   uint64 `json:"size"`
	VRAM   uint64 `json:"size_vram"`
}
type resourceInput struct {
	Process   *processSelection  `json:"process,omitempty"`
	Model     *residentSelection `json:"model,omitempty"`
	Revision  *uint32            `json:"revision,omitempty"`
	Selection string             `json:"selection,omitempty"`
}
type bindingQuery struct {
	Workspace  uuid.UUID  `json:"workspace_id"`
	Device     uuid.UUID  `json:"device_id"`
	Project    uuid.UUID  `json:"project_id"`
	Agent      string     `json:"agent"`
	DeviceFlag *bool      `json:"use_device_flag"`
	Operation  string     `json:"operation"`
	Ticket     *uuid.UUID `json:"ticket_id,omitempty"`
}
type agentChange struct {
	Action   string   `json:"action"`
	Revision *uint32  `json:"revision"`
	ID       [16]byte `json:"request_id"`
}
type deckRequest struct {
	Turn   *repairTurn   `json:"turn,omitempty"`
	Repair *agentChange  `json:"repair,omitempty"`
	Target *bindingQuery `json:"target,omitempty"`
	Cache  string        `json:"cache,omitempty"`
	Entry  int64         `json:"entry,omitempty"`
	Hold   int64         `json:"hold,omitempty"`
	resourceInput
	Action string `json:"action"`
	Epoch  uint64 `json:"epoch,omitempty"`
	Choice *[]int `json:"choice,omitempty"`
	Job    uint64 `json:"job,omitempty"`
	Scan   int64  `json:"scan,omitempty"`
	Offset uint32 `json:"offset,omitempty"`
	Cursor *[]int `json:"cursor,omitempty"`
	Remote bool   `json:"remote,omitempty"`
}
type deckReply struct {
	Code      string          `json:"code"`
	State     string          `json:"state"`
	Epoch     uint64          `json:"epoch"`
	Actions   []string        `json:"actions"`
	Workspace json.RawMessage `json:"workspace,omitempty"`
	Instances json.RawMessage `json:"instances,omitempty"`
}
type deckCall func(any, any) error

func deckCommand(args []string, in io.Reader, out io.Writer) error {
	var ref string
	if len(args) == 3 && args[0] == "task" && slices.Contains([]string{"submit", "status", "cancel", "prepare", "recover"}, args[1]) {
		ref = args[2]
		args = args[:2]
	}
	if len(args) < 1 || len(args) > 2 {
		return invalid
	}
	for _, a := range args {
		if strings.ContainsAny(a, " \n\t") {
			return invalid
		}
	}
	op := strings.Join(args, " ")
	if len(args) == 1 && deckActions[op] == "" {
		return invalid
	}
	inv := deckInventory()
	if op == "status" {
		next := "Install Deck from its official MSI or repair the registration."
		verified := false
		if inv.Installation == "registered" {
			if _, release, err := verifiedDeck(inv.Version); err == nil {
				release()
				verified = true
				next = "Use deck agent status to check the local connection."
			} else {
				next = "Repair the official signed Deck installation."
			}
		}
		if inv.Installation == "unsupported" {
			next = "Deck local commands require Windows."
		}
		return json.NewEncoder(out).Encode(struct {
			deckStatus
			Verified bool   `json:"verified"`
			Next     string `json:"next"`
		}{inv, verified, next})
	}
	if inv.Installation != "registered" {
		return fmt.Errorf("deck_%s: install or repair Deck before using local operations", inv.Installation)
	}
	host, release, err := verifiedDeck(inv.Version)
	if err != nil {
		return err
	}
	defer release()
	if op == "update status" {
		root, err := deckDataRoot()
		if err != nil {
			return deckUnavailable
		}
		pending := false
		if _, err = os.Lstat(filepath.Join(root, "update.pending")); err == nil {
			pending = true
		} else if !os.IsNotExist(err) {
			return deckUnavailable
		}
		type observation struct {
			Decision string          `json:"decision"`
			Activity json.RawMessage `json:"activity,omitempty"`
		}
		state := observation{}
		raw, _ := json.Marshal(map[string]string{"operation": "quiescence", "directory": root})
		if inv.Process != "not_running" || deckInvoke(host, []string{"--update-check"}, raw, &state) != nil || state.Decision != "idle" && state.Decision != "defer" {
			state = observation{Decision: "unknown"}
		}
		return json.NewEncoder(out).Encode(map[string]any{"registered_version": inv.Version, "process": inv.Process, "pending_marker": pending, "quiescence": state, "checked_at": time.Now().UTC()})
	}
	if op == "update check" {
		return deckOnce(host, op, in, out)
	}
	// Check the installed protocol before opening a local transport.
	var info struct {
		Protocol int
		Headless int `json:"headless_protocol"`
		Doctor   int `json:"doctor_protocol"`
		Reason   string
	}
	if deckInvoke(host, []string{"--local-client-info"}, nil, &info) != nil || info.Protocol != 1 || info.Headless != 1 {
		return deckOld
	}

	if info.Reason == "distribution" || info.Reason == "webview" {
		return deckUnavailable
	}
	if op == "task recover" || op == "task prepare" {
		return deckPlan(host, op, ref, in, out)
	}
	if op == "task submit" || op == "task status" || op == "task cancel" {
		id, e := uuid.Parse(ref)
		if e != nil || id == uuid.Nil {
			return invalid
		}
		raw, e := deckReceipt(host, id, nil)
		if e != nil {
			return e
		}
		defer clear(raw)
		var v struct{ OperationID string }
		if json.Unmarshal(raw, &v) != nil || v.OperationID != id.String() {
			return invalid
		}
		return deckOnce(host, op, bytes.NewReader(raw), out)
	}
	if args[0] == "cleanup" && len(args) == 2 && deckActions[op] == "" {
		return cleanupCommand(host, args[1], in, out)
	}
	if deckActions[op] == "" {
		return deckOld
	}
	q, err := deckInput(op, in)
	if err != nil {
		return err
	}
	mode := "--headless-service"
	if strings.HasPrefix(op, "agent ") {
		if info.Doctor != 1 {
			return deckOld
		}
		mode = "--doctor-service"
	}
	return deckPipe(host, mode, func(call deckCall) error {
		result, err := deckExchange(call, q)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	})
}

func deckInput(op string, in io.Reader) (deckRequest, error) {
	q := deckRequest{Action: deckActions[op]}
	switch op {
	case "agent select":
		var v struct {
			Action   string    `json:"action"`
			Revision *uint32   `json:"revision"`
			ID       uuid.UUID `json:"request_id"`
		}
		b, e := dailyInput(in)
		if e != nil || len(b) > 512 || strictInput(b, &v) != nil || v.Revision == nil || v.ID == uuid.Nil || !slices.Contains([]string{"default", "codex", "disable", "revoke"}, v.Action) {
			return q, invalid
		}
		q.Repair = &agentChange{v.Action, v.Revision, v.ID}
	case "task binding":
		var target bindingQuery
		b, err := dailyInput(in)
		if err != nil || len(b) > 3072 || strictInput(b, &target) != nil || target.Workspace == uuid.Nil || target.Project == uuid.Nil || target.Device == uuid.Nil || target.Agent != "codex" || target.DeviceFlag == nil || target.Operation == "" || target.Ticket != nil && *target.Ticket == uuid.Nil {
			return q, invalid
		}
		q.Target = &target
	case "resources stop", "resources unload", "resources check", "resources configure":
		b, err := dailyInput(in)
		if err != nil || len(b) > 3072 || strictInput(b, &q.resourceInput) != nil {
			return q, invalid
		}
		if (q.Process != nil) != (op == "resources stop") || (q.Model != nil) != (op == "resources unload") || (q.Revision != nil) != (op == "resources check" || op == "resources configure") || (q.Selection != "") != (op == "resources configure") {
			return q, invalid
		}
		if q.Process != nil && (q.Process.PID == 0 || q.Process.Birth == "") || q.Model != nil && (q.Model.Name == "" || q.Model.Digest == "") || q.Selection != "" && !regexp.MustCompile("^[0-9a-f]{64}$").MatchString(q.Selection) {
			return q, invalid
		}
	case "cleanup cache", "cleanup cache-apply":
		var v struct{ Cache string }
		b, e := dailyInput(in)
		if e != nil || strictInput(b, &v) != nil || !slices.Contains([]string{"pip", "uv", "npm", "pnpm"}, v.Cache) {
			return q, invalid
		}
		q.Cache = v.Cache
	case "cleanup hold", "cleanup restore", "storage verify", "storage scan", "storage space", "storage duplicates", "resources models", "task context":
		var v struct {
			Entry, Hold    int64
			Choice, Cursor *[]int
			Remote         bool
			Scan           int64
			Offset         uint32
		}
		// Reading no options is valid for pages and recent task context.
		if f, ok := in.(*os.File); ok {
			if info, e := f.Stat(); e == nil && info.Mode()&os.ModeCharDevice != 0 {
				in = nil
			}
		}
		if in != nil {
			b, e := io.ReadAll(io.LimitReader(in, 4097))
			if e != nil || len(b) > 4096 {
				return q, invalid
			}
			if len(bytes.TrimSpace(b)) > 0 {
				if _, e = businessFields(b); e != nil || strictInput(b, &v) != nil {
					return q, invalid
				}
			}
		}
		for _, a := range []*[]int{v.Choice, v.Cursor} {
			if a == nil {
				continue
			}
			if len(*a) != 16 {
				return q, invalid
			}
			for _, x := range *a {
				if x < 0 || x > 255 {
					return q, invalid
				}
			}
		}
		if (op == "cleanup hold") != (v.Entry > 0) || (op == "cleanup restore") != (v.Hold > 0) || v.Hold < 0 || v.Entry < 0 {
			return q, invalid
		}
		if (op == "cleanup hold" || op == "storage verify") && v.Scan <= 0 {
			return q, invalid
		}
		if (op == "cleanup restore" || op == "cleanup hold") && v.Offset != 0 || op == "cleanup restore" && v.Scan != 0 {
			return q, invalid
		}
		q.Entry = v.Entry
		q.Hold = v.Hold
		if slices.Contains([]string{"storage scan", "cleanup hold", "cleanup restore"}, op) != (v.Choice != nil) || op != "task context" && (v.Cursor != nil || v.Remote) || v.Remote && v.Cursor == nil || v.Scan < 0 || v.Offset > 0 && v.Scan == 0 || v.Scan > 0 && (op == "task context" || op == "storage scan") {
			return q, invalid
		}
		q.Choice = v.Choice
		q.Cursor = v.Cursor
		q.Remote = v.Remote
		q.Scan = v.Scan
		q.Offset = v.Offset
	}
	return q, nil
}

func deckExchange(call deckCall, q deckRequest) (deckReply, error) {
	var empty, first deckReply
	if err := call(deckRequest{Action: "start"}, &first); err != nil {
		return empty, err
	}
	if first.Code != "ok" || first.Epoch == 0 || first.State != "ready" && first.State != "busy" {
		return empty, deckUnavailable
	}
	send := func(req deckRequest) (deckReply, error) {
		if !slices.Contains(first.Actions, req.Action) {
			return empty, deckOld
		}
		req.Epoch = first.Epoch
		var r deckReply
		if err := call(req, &r); err != nil {
			return empty, err
		}
		if r.Epoch != first.Epoch || r.Code == "stale_endpoint" {
			return empty, errors.New("stale_endpoint: restart discovery")
		}
		if r.Code != "ok" {
			switch r.Code {
			case "denied", "stale_target", "busy", "invalid_request", "unavailable":
				return empty, deckFailure(r.Code)
			}
			return empty, deckUnavailable
		}
		if r.State != "ready" && r.State != "busy" {
			return empty, deckUnavailable
		}
		if req.Action != "capabilities" && req.Action != "status" && req.Action != "instances" && (len(r.Workspace) == 0 || string(r.Workspace) == "null") {
			return empty, deckUnavailable
		}
		if req.Action == "instances" && (len(r.Instances) == 0 || string(r.Instances) == "null") {
			return empty, deckUnavailable
		}
		return r, nil
	}
	if q.Action != "storage_scan" {
		result, err := send(q)
		if err != nil && slices.Contains([]string{"repair_select", "resources_stop", "resources_unload", "resources_configure", "cleanup_hold", "cleanup_restore", "cleanup_cache_apply"}, q.Action) && err != deckOld && err != deckFailure("denied") && err != deckFailure("stale_target") && err != deckFailure("invalid_request") {
			return empty, errors.Join(err, unknownWrite)
		}
		return result, err
	}
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	reply, err := send(q)
	if err != nil {
		return empty, err
	}
	var job struct {
		ID    uint64
		State string
	}
	if json.Unmarshal(reply.Workspace, &job) != nil || job.ID == 0 {
		return empty, unknownWrite
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-interrupt:
			if _, err = send(deckRequest{Action: "storage_cancel", Job: job.ID}); err != nil {
				return empty, unknownWrite
			}
		case <-tick.C:
		}
		r, err := send(deckRequest{Action: "storage_status"})
		if err != nil {
			return empty, unknownWrite
		}
		var s struct {
			Job struct {
				ID    uint64
				State string
			}
		}
		if json.Unmarshal(r.Workspace, &s) != nil || s.Job.ID != job.ID {
			return empty, unknownWrite
		}
		switch s.Job.State {
		case "running", "cancelling":
			continue
		case "complete", "partial", "failed", "cancelled":
			return r, nil
		default:
			return empty, unknownWrite
		}
	}
}

func deckPipe(host, mode string, run func(deckCall) error) error {
	return deckPipeTimeout(host, mode, 30*time.Minute, run)
}
func deckPipeTimeout(host, mode string, timeout time.Duration, run func(deckCall) error) error {
	return deckPipeContext(context.Background(), host, mode, timeout, run)
}
func deckPipeContext(parent context.Context, host, mode string, timeout time.Duration, run func(deckCall) error) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, host, mode)
	cmd.Dir = filepath.Dir(host)
	in, e := cmd.StdinPipe()
	if e != nil {
		return deckUnavailable
	}
	defer in.Close()
	out, e := cmd.StdoutPipe()
	if e != nil {
		return deckUnavailable
	}
	defer out.Close()
	if cmd.Start() != nil {
		return deckUnavailable
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 4096), 8<<20)
	err := run(func(q, r any) error {
		if json.NewEncoder(in).Encode(q) != nil || !scanner.Scan() || json.Unmarshal(scanner.Bytes(), r) != nil {
			return deckUnavailable
		}
		return nil
	})
	in.Close()
	timer := time.AfterFunc(5*time.Second, cancel)
	defer timer.Stop()
	e = cmd.Wait()
	if err != nil {
		return err
	}
	if e != nil {
		return deckUnavailable
	}
	return nil
}

func deckInvoke(host string, args []string, data []byte, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, host, args...)
	cmd.Dir = filepath.Dir(host)
	cmd.Stdin = bytes.NewReader(data)
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return deckUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(pipe, 1<<20+1))
	pipe.Close()
	exit := cmd.Wait()
	if err != nil || len(raw) > 1<<20 || json.Unmarshal(raw, out) != nil {
		return deckUnavailable
	}
	if exit != nil && args[0] != "--local-client-info" {
		return deckUnavailable
	}
	return nil
}

func deckOnce(host, op string, in io.Reader, out io.Writer) error {
	raw, err := dailyInput(in)
	if err != nil || len(raw) > 16384 {
		return invalid
	}
	args := []string{"--update-check"}
	var handle struct {
		Version                         int
		PID                             uint32
		RequestID, OperationID, Project string
		Digest, Secret                  []int
	}
	if op != "update check" {
		if len(raw) > 1536 || strictInput(raw, &handle) != nil || handle.Version != 1 || handle.PID == 0 || handle.Project == "" || handle.RequestID == "" || !regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$").MatchString(handle.OperationID) || len(handle.Digest) != 32 || len(handle.Secret) != 16 {
			return invalid
		}
		if op != "task status" && !approveOnce(fmt.Sprintf("%s project %s request %s operation %s pid %d", op, handle.Project, handle.RequestID, handle.OperationID, handle.PID)) {
			return ownerRequired
		}
		args = []string{"--local-task", strings.TrimPrefix(op, "task ")}
	} else {
		fields, _ := businessFields(raw)
		if fields["operation"] != nil {
			return invalid
		}
	}
	var result map[string]json.RawMessage
	err = deckInvoke(host, args, raw, &result)
	if msg := result["error"]; msg != nil {
		var code string
		_ = json.Unmarshal(msg, &code)
		switch code {
		case "denied", "expired", "offline", "busy":
			return errors.New("deck_" + code)
		}
		return unknownWrite
	}
	if err != nil || result == nil {
		if op == "task submit" || op == "task cancel" {
			return unknownWrite
		}
		return deckUnavailable
	}
	if op != "update check" {
		for k, want := range map[string]string{"operationId": handle.OperationID, "project": handle.Project, "requestId": handle.RequestID} {
			var id string
			if json.Unmarshal(result[k], &id) != nil || id != want {
				return unknownWrite
			}
		}
		if len(result["phase"]) == 0 {
			return unknownWrite
		}
		for k := range result {
			if !slices.Contains([]string{"operationId", "requestId", "project", "phase", "finished", "answerAvailableInDesktop", "events", "truncated"}, k) {
				delete(result, k)
			}
		}
	}
	return json.NewEncoder(out).Encode(result)
}

// Preserve the exact canonical plan bytes. Recovery is lookup only, never submission.
func deckPlan(host, op, pid string, in io.Reader, out io.Writer) error {
	args := []string{"--recover-task"}
	var target uint64
	if pid != "" {
		n, err := strconv.ParseUint(pid, 10, 32)
		if err != nil || n == 0 {
			return invalid
		}
		target = n
		args = []string{"--attach-recovery", pid}
	}
	if in == nil {
		return invalid
	}
	b, e := io.ReadAll(io.LimitReader(in, 6145))
	if e != nil || len(b) == 0 || len(b) > 6144 {
		return invalid
	}
	header, _, _ := bytes.Cut(b, []byte("\n"))
	var plan struct{ Target struct{ Execution []int } }
	if json.Unmarshal(header, &plan) != nil || len(plan.Target.Execution) != 16 {
		return invalid
	}
	var key uuid.UUID
	for i, x := range plan.Target.Execution {
		if x < 0 || x > 255 {
			return invalid
		}
		key[i] = byte(x)
	}
	if key == uuid.Nil {
		return invalid
	}
	if op == "task prepare" {
		if target == 0 {
			return invalid
		}
		if !approveOnce(fmt.Sprintf("Present the original plan for operation %s to local Deck PID %d for review", key, target)) {
			return ownerRequired
		}
		var handle json.RawMessage
		if deckInvoke(host, []string{"--attach-task", pid}, append([]byte("-\n"), b...), &handle) != nil {
			return unknownWrite
		}
		defer clear(handle)
		var v struct {
			OperationID string
			RequestID   string
			Project     string
			PID         uint64
			Version     int
		}
		if json.Unmarshal(handle, &v) != nil || v.OperationID != key.String() || v.PID != target || v.Version != 1 {
			return unknownWrite
		}
		if _, e := deckReceipt(host, key, handle); e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(map[string]any{"operation_id": key, "project": v.Project, "request_id": v.RequestID, "submitted": false})
	}
	var ans struct {
		Operation string          `json:"operationId"`
		Phase     json.RawMessage `json:"phase"`
		Replay    *bool           `json:"replay"`
	}
	if deckInvoke(host, args, append([]byte("-\n"), b...), &ans) != nil || ans.Replay == nil || *ans.Replay || len(ans.Phase) == 0 {
		return unknownWrite
	}
	if id, err := uuid.Parse(ans.Operation); err != nil || id != key {
		return unknownWrite
	}
	return json.NewEncoder(out).Encode(ans)
}
func cleanupCommand(host, action string, in io.Reader, out io.Writer) error {
	type request struct {
		Action string   `json:"action"`
		Tokens []string `json:"tokens,omitempty"`
		Plan   string   `json:"plan,omitempty"`
		Cursor *uint64  `json:"cursor,omitempty"`
	}
	q := request{}
	switch action {
	case "list", "scan":
	case "preview", "status", "confirm", "resume", "cancel":
		b, err := dailyInput(in)
		if err != nil || len(b) > 63000 || strictInput(b, &q) != nil || q.Action != "" {
			return invalid
		}
		if action == "preview" {
			if len(q.Tokens) == 0 || q.Plan != "" || q.Cursor != nil {
				return invalid
			}
		} else if !regexp.MustCompile("^[0-9a-f]{64}$").MatchString(q.Plan) || len(q.Tokens) != 0 || (action == "resume") != (q.Cursor != nil) {
			return invalid
		}
	default:
		return deckOld
	}
	q.Action = action
	return deckPipe(host, "--workspace-cleanup", func(call deckCall) error {
		type reply struct {
			Plan    string
			State   string
			Cursor  uint64
			Total   int
			Expires int64
			Error   string
			Stale   bool `json:"duplicate_or_stale"`
		}
		send := func(v request) (json.RawMessage, reply, error) {
			var raw json.RawMessage
			var r reply
			if call(v, &raw) != nil || json.Unmarshal(raw, &r) != nil {
				return nil, r, deckUnavailable
			}
			if r.Error != "" || r.Stale || v.Plan != "" && r.Plan != v.Plan {
				return nil, r, errors.New("cleanup_conflict: read status and preview again")
			}
			return raw, r, nil
		}
		status := request{Action: "status", Plan: q.Plan}
		if action == "confirm" || action == "resume" {
			_, r, e := send(status)
			if e != nil {
				return e
			}
			if r.Expires <= time.Now().Unix() || action == "confirm" && (r.State != "preview" || r.Cursor != 0) || action == "resume" && (*q.Cursor != r.Cursor || r.State != "paused" && r.State != "interrupted") {
				return errors.New("cleanup_stale")
			}
			if !approveOnce(fmt.Sprintf("Clean one item from reviewed plan %s, cursor %d of %d", r.Plan, r.Cursor, r.Total)) {
				return ownerRequired
			}
		}
		raw, r, e := send(q)
		if action == "confirm" || action == "resume" || action == "cancel" {
			if e != nil {
				return unknownWrite
			}
			after, v, err := send(status)
			if err != nil || v.Cursor != r.Cursor || v.State != r.State {
				return unknownWrite
			}
			raw = after
		}
		if e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(raw)
	})
}
