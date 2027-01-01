package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

type repairItem struct {
	ProgramResult string             `json:"program_result,omitempty"`
	Agent         *agentReceipt      `json:"agent,omitempty"`
	Operation     string             `json:"operation"`
	Key           uuid.UUID          `json:"request_id"`
	State         string             `json:"state"`
	Executor      string             `json:"executor"`
	Impact        string             `json:"impact"`
	Before        *doctorObservation `json:"before,omitempty"`
	After         *doctorObservation `json:"after,omitempty"`
	Reason        string             `json:"reason,omitempty"`
	Rollback      string             `json:"rollback"`
}
type repairRun struct {
	ID              uuid.UUID    `json:"run_id"`
	Scope           checkScope   `json:"scope"`
	Started         int64        `json:"started_at"`
	Updated         int64        `json:"updated_at"`
	State           string       `json:"state"`
	Items           []repairItem `json:"items"`
	Success         int          `json:"success"`
	Pending         int          `json:"pending"`
	Unverified      int          `json:"unverified"`
	CancelRequested bool         `json:"cancel_requested"`
}

// The journal is DPAPI protected. Only its Run field may leave the client.
type repairJournal struct {
	Schema   int
	Identity string
	Run      repairRun
	Plans    map[uuid.UUID]repairPlan
}
type repairPlan struct {
	Resource, Before, Expected string
	Snapshot                   json.RawMessage
	Grant                      *agentBinding
}
type repairDriver interface {
	Plan(doctorObservation) (repairPlan, error)
	Version(repairPlan) (string, error)
	Allowed(repairPlan) bool
	Apply(repairPlan, uuid.UUID) error
	Restore(repairPlan) error
}
type repairEngine struct {
	target doctorTarget
	check  func(string) doctorObservation
	driver func(string) repairDriver
	ask    agentTransport
}

func (t doctorTarget) engine() repairEngine {
	return repairEngine{target: t, check: t.probe, ask: t.askDeck, driver: func(op string) repairDriver {
		switch op {
		case "workspace.open":
			return workspaceRepair{t}
		case "skills":
			return skillInstall{t.home}
		case "memory.status", "memory.local-charter":
			return memoryReconnect{t}
		case "cursor.hook":
			return hostRepair{t, "hook"}
		case "hook", "cli":
			return hostRepair{t, op}
		}
		return nil
	}}
}
func (t doctorTarget) identity() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(t.native+"\x00"+t.home+"\x00"+t.dir)))
}
func (t doctorTarget) records() string { return productJoin(t.base, "doctor") }
func (t doctorTarget) record(id uuid.UUID) string {
	return filepath.Join(t.records(), id.String()+".dpapi")
}
func (t doctorTarget) readRun(id uuid.UUID) (repairJournal, error) {
	var j repairJournal
	raw, err := os.ReadFile(t.record(id))
	if err != nil {
		return j, err
	}
	data, err := protect(raw, true)
	if err != nil {
		return j, invalid
	}
	defer clear(data)
	if json.Unmarshal(data, &j) != nil || j.Schema != 1 || j.Run.ID != id || j.Identity != t.identity() || j.Run.Scope != t.scope {
		return repairJournal{}, invalid
	}
	return j, nil
}
func (r *repairRun) counts() {
	r.Success, r.Pending, r.Unverified = 0, 0, 0
	for _, item := range r.Items {
		switch item.State {
		case "healthy", "verified":
			r.Success++
		case "not_applicable":
		case "unverified", "awaiting_event":
			r.Unverified++
		default:
			r.Pending++
		}
	}
}
func (e repairEngine) persist(j *repairJournal) error {
	j.Run.Updated = time.Now().Unix()
	j.Run.counts()
	return saveProtected(e.target.record(j.Run.ID), j)
}
func (t doctorTarget) cancelled(id uuid.UUID) bool {
	_, err := os.Lstat(t.record(id) + ".cancel")
	return !os.IsNotExist(err)
}

func (t doctorTarget) runCommand(args []string, out io.Writer) error {
	if !filepath.IsAbs(t.base) || !filepath.IsAbs(t.home) {
		return invalid
	}
	enc := json.NewEncoder(out)
	if slices.Equal(args, []string{"history"}) {
		entries, err := os.ReadDir(t.records())
		if err != nil && !os.IsNotExist(err) {
			return invalid
		}
		runs := []repairRun{}
		for _, f := range entries {
			if !strings.HasSuffix(f.Name(), ".dpapi") {
				continue
			}
			id, err := uuid.Parse(strings.TrimSuffix(f.Name(), ".dpapi"))
			if err != nil {
				continue
			}
			if j, err := t.readRun(id); err == nil {
				runs = append(runs, j.Run)
			}
		}
		slices.SortFunc(runs, func(a, b repairRun) int { return int(b.Started - a.Started) })
		return enc.Encode(runs)
	}
	action := args[0]
	var ops []string
	var id uuid.UUID
	if action == "repair" {
		args = args[1:]
		if len(args) >= 2 && args[len(args)-2] == "--run-id" {
			raw := args[len(args)-1]
			if _, ok := canonicalUUID(raw); !ok {
				return invalid
			}
			id = uuid.MustParse(raw)
			args = args[:len(args)-2]
		} else {
			id = uuid.New()
		}
		switch {
		case slices.Equal(args, []string{"--all"}):
			ops = []string{"skills", "hook", "cli", "deck.capabilities", "workspace.open"}
			if currentIdentity(t.native).Agent != "cursor" {
				if _, err := (hostRepair{t, "hook"}).loadPin(); err == nil {
					ops = append(ops, "cursor.hook")
				}
			}
			if t.scope.Project != uuid.Nil {
				ops = append(ops, "status", "capabilities", "memory.local-charter", "memory.status", "repository")
			}
		case len(args) == 2 && args[0] == "--for" && validDoctorOperation(args[1]):
			ops = []string{args[1]}
		default:
			return invalid
		}
		if os.MkdirAll(t.records(), 0700) != nil {
			return invalid
		}
	} else {
		if len(args) != 2 || !slices.Contains([]string{"status", "cancel", "resume"}, action) {
			return invalid
		}
		if _, ok := canonicalUUID(args[1]); !ok {
			return invalid
		}
		id = uuid.MustParse(args[1])
	}
	j, err := t.readRun(id)
	if action == "status" || action == "cancel" {
		if err != nil {
			return invalid
		}
		if action == "cancel" && (j.Run.State == "running" || j.Run.State == "partial") {
			marker, err := os.OpenFile(t.record(id)+".cancel", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err == nil {
				_ = marker.Close()
			} else if !os.IsExist(err) {
				return invalid
			}
		}
		j.Run.CancelRequested = t.cancelled(id)
		return enc.Encode(j.Run)
	}
	release, err := relocationLock(t.records(), "doctor/run/"+id.String())
	if err != nil {
		return errors.New("Doctor run locked or protected storage unavailable")
	}
	defer release()
	j, err = t.readRun(id)
	e := t.engine()
	if os.IsNotExist(err) && action == "repair" {
		j = repairJournal{Schema: 1, Identity: t.identity(), Plans: map[uuid.UUID]repairPlan{}, Run: repairRun{ID: id, Scope: t.scope, Started: time.Now().Unix(), State: "running"}}
		for _, op := range ops {
			impact := "Verify the original operation without replaying writes."
			if op == "skills" {
				impact = "Restore missing or recognized older bundled files in the local host skill directory. Preserve custom content."
			}
			switch op {
			case "workspace.open":
				impact = "If protected, permit Deck’s authorized local agent to inspect anonymous folder matches and change one workspace reference."
			case "deck.capabilities":
				impact = "Connect to the previously trusted standalone service only when idle."
			case "memory.status", "memory.local-charter":
				impact = "Reconnect a previously moved local Memory binding to the verified Hub."
			case "cli", "hook", "cursor.hook":
				impact = "Restore an explicitly protected local registration if missing."
			}
			j.Run.Items = append(j.Run.Items, repairItem{Operation: op, Key: uuid.New(), State: "pending", Executor: "client", Rollback: "none", Impact: impact})
		}
		if err = e.persist(&j); err != nil {
			return err
		}
	} else if err != nil {
		return invalid
	} else if action == "repair" {
		if len(ops) != len(j.Run.Items) {
			return invalid
		}
		for i, op := range ops {
			if j.Run.Items[i].Operation != op {
				return invalid
			}
		}
		return enc.Encode(j.Run)
	}
	if j.Run.State == "running" || action == "resume" && j.Run.State == "partial" {
		if stderr := doctorStderr(out); stderr != nil {
			// Emit scope before the first effect. stdout remains one JSON value.
			fmt.Fprintf(stderr, "Doctor %s • project %s • device %s (zero = local/default)\n", id, t.scope.Project, t.scope.Device)
			for _, item := range j.Run.Items {
				fmt.Fprintf(stderr, "%s [%s] %s\n", item.Operation, item.Executor, item.Impact)
			}
		}
		if err = e.execute(&j); err != nil {
			return err
		}
	}
	return enc.Encode(j.Run)
}

func (e repairEngine) execute(j *repairJournal) error {
	r := &j.Run
	r.State = "running"
	for i := range r.Items {
		item := &r.Items[i]
		switch item.State {
		case "consulting":
			item.State = "unverified"
			item.Reason = "agent_interrupted_no_replay"
			if item.Agent != nil {
				item.Agent.Stop = "exit_unconfirmed"
			}
			continue
		case "pending", "connecting", "applying", "rolling_back", "waiting", "awaiting_event":
		default:
			continue
		}
		if e.target.cancelled(r.ID) && (item.State == "pending" || item.State == "waiting") {
			item.State = "cancelled"
		} else if err := e.step(j, item); err != nil {
			return err
		} else if item.Operation == "workspace.open" && item.Agent == nil && item.ProgramResult == "" && item.State == "failed" && (item.Reason == "no_effect" || item.Rollback == "restored") && !e.target.cancelled(r.ID) {
			item.ProgramResult = item.Reason
			item.State = "pending"
			if err := e.step(j, item); err != nil {
				return err
			}
		}
		if err := e.persist(j); err != nil {
			return err
		}
	}
	r.CancelRequested = e.target.cancelled(r.ID)
	r.counts()
	switch {
	case r.CancelRequested:
		r.State = "cancelled"
	case r.Pending+r.Unverified > 0:
		r.State = "partial"
	case r.Success == 0:
		r.State = "not_applicable"
	default:
		r.State = "complete"
	}
	return e.persist(j)
}
func sameOriginal(a, b doctorObservation) bool {
	return a.Operation == b.Operation && a.Condition == b.Condition && a.Scope == b.Scope && a.Actor == b.Actor && a.Workspace == b.Workspace
}
func (e repairEngine) step(j *repairJournal, item *repairItem) error {
	op := item.Operation
	check := func() doctorObservation { o := e.check(op); o.Run = j.Run.ID; return o }
	driver := e.driver(op)
	resume := item.State == "applying" || item.State == "rolling_back" || item.State == "awaiting_event"
	if !resume {
		first := check()
		if item.Before == nil {
			item.Before = &first
		} else {
			item.After = &first
		}
		item.Reason = first.Reason
		switch first.State {
		case "ready":
			item.State = "healthy"
			if !sameOriginal(*item.Before, first) {
				item.State = "blocked"
				item.Reason = "identity_changed"
			}
			return nil
		case "not_applicable":
			item.State = first.State
			return nil
		case "blocked":
			item.State = "blocked"
			if first.Code == "ACCESS_DENIED" {
				item.State = "authorization_required"
			}
			return nil
		}
		if first.State == "unknown" {
			item.State = "waiting"
			return nil
		}
		if op == "deck.capabilities" && first.Code == "DECK_DISCONNECTED" && item.Before.Installed == first.Installed {
			return e.restoreEndpoint(j, item, e.target.connectDeck)
		}
		if driver == nil {
			item.State = "blocked"

			return nil
		}
	}
	if driver == nil {
		item.State = "unverified"
		item.Reason = "executor_unavailable"
		return nil
	}
	resource := op
	if op == "cursor.hook" {
		resource = "hook"
	}
	if strings.HasPrefix(op, "memory.") {
		resource = "memory"
	}
	lock, err := relocationLock(e.target.records(), "doctor/resource/"+resource)
	if err != nil {
		if !resume {
			item.State = "waiting"
		} else {
			return errors.New("Doctor resource busy. Resume this run after the active write finishes.")
		}
		item.Reason = "resource_busy"
		return nil
	}
	defer lock()
	p := j.Plans[item.Key]
	if !resume {
		latest := check()
		if !sameOriginal(*item.Before, latest) || latest.State != item.Before.State || !slices.Equal(item.Before.Evidence, latest.Evidence) || latest.Reason != item.Before.Reason {
			item.State = "blocked"
			item.Reason = "changed_since_diagnosis"
			item.After = &latest
			return nil
		}
		p, err = driver.Plan(latest)
		if op == "workspace.open" && (err != nil || item.ProgramResult != "") {
			p, err = e.delegate(j, item, latest)
			if err != nil || p.Resource == "" {
				return err
			}
		}
		if err != nil || p.Resource == "" || p.Expected == "" || p.Before == p.Expected {
			item.State = "blocked"
			item.Reason = "no_safe_plan"
			return nil
		}
		j.Plans[item.Key] = p
	}
	version, err := driver.Version(p)
	if resume {
		// A missing receipt is never permission to issue the write again.
		if err != nil || version != p.Expected {
			item.State = "unverified"
			item.Reason = "receipt_unknown_no_replay"
			if item.Rollback == "pending" && err == nil && version == p.Before {
				item.State = "failed"
				item.Rollback = "restored"
			}
			return nil
		}
	} else {
		if err != nil || version != p.Before {
			item.State = "blocked"
			item.Reason = "concurrent_change"
			return nil
		}
		item.State = "applying"
		if err = e.persist(j); err != nil {
			return err
		}
		if e.target.cancelled(j.Run.ID) {
			item.State = "cancelled"
			return nil
		}
		if !driver.Allowed(p) || !e.stillAuthorized(j, p) {
			item.State = "authorization_required"
			item.Reason = "write_not_authorized"
			return nil
		}
		if e.target.cancelled(j.Run.ID) {
			item.State = "cancelled"
			return nil
		}
		err = driver.Apply(p, item.Key)
		if err != nil {
			item.Reason = "write_failed_or_receipt_lost"
		}
	}
	after := check()
	if op == "cli" && after.State == "ready" && !(hostRepair{e.target, op}).verifyCLI() {
		after.result("CLI_PATH", "client.path", "failed", "fresh_process_failed", "Check the protected binary.")
	}
	item.After = &after
	version, vErr := driver.Version(p)
	if (op == "hook" || op == "cursor.hook") && item.State != "rolling_back" && !e.target.cancelled(j.Run.ID) && after.Reason == "no_event_receipt" && vErr == nil && version == p.Expected {
		item.State = "awaiting_event"
		item.Reason = "resume_after_next_session_start"
		return nil
	}
	if item.State != "rolling_back" && !e.target.cancelled(j.Run.ID) && sameOriginal(*item.Before, after) && after.State == "ready" && vErr == nil && version == p.Expected {
		item.State = "verified"
		item.Reason = "original_operation_verified"
		if op == "workspace.open" && p.Grant != nil && e.stillAuthorized(j, p) && !e.target.cancelled(j.Run.ID) {
			if (workspaceRepair{e.target}).remember(p) != nil {
				item.Reason = "verified_protection_not_updated"
			}
		}
		return nil
	}
	item.State = "unverified"
	item.Reason = "original_operation_not_verified"
	if vErr != nil || version != p.Expected {
		if vErr == nil && version == p.Before {
			item.State = "failed"
			item.Reason = "no_effect"
		} else {
			item.Rollback = "skipped_changed"
		}
		return nil
	}
	item.State = "rolling_back"
	item.Rollback = "pending"
	if err = e.persist(j); err != nil {
		return err
	}
	item.State = "failed"
	if !driver.Allowed(p) || !e.stillAuthorized(j, p) {
		item.Rollback = "authorization_required"
		return nil
	}
	if err = driver.Restore(p); err != nil {
		item.Rollback = "failed"
		return nil
	}
	version, err = driver.Version(p)
	if err != nil || version != p.Before {
		item.Rollback = "failed"
		return nil
	}
	item.Rollback = "restored"
	if e.target.cancelled(j.Run.ID) {
		item.State = "cancelled"
	}
	return nil
}
