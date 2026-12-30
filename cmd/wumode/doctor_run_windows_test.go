package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDoctorRunHeadless(t *testing.T) {
	base, home := t.TempDir(), t.TempDir()
	t.Setenv("USERPROFILE", home)
	native := uuid.NewString()
	id := uuid.NewString()
	call := func(args ...string) repairRun {
		t.Helper()
		var b bytes.Buffer
		if err := run(append([]string{"doctor"}, args...), base, native, nil, &b); err != nil {
			t.Fatal(err)
		}
		var result repairRun
		if json.Unmarshal(b.Bytes(), &result) != nil || result.ID.String() != id || strings.Contains(b.String(), native) || strings.Contains(b.String(), "Snapshot") || strings.Contains(b.String(), home) {
			t.Fatal("invalid report", b.String())
		}
		return result
	}
	args := []string{"repair", "--for", "skills", "--run-id", id, "--json"}
	r := call(args...)
	if r.State != "complete" || r.Items[0].State != "verified" || r.Items[0].Before.State == "ready" || r.Items[0].After.State != "ready" {
		t.Fatalf("%+v %+v", r, r.Items[0])
	}
	if err := skillCommand(home, []string{"verify"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, repeat := range [][]string{args, {"status", id}, {"resume", id}, {"cancel", id}} {
		if x := call(repeat...); x.State != "complete" || x.Items[0].Key != r.Items[0].Key {
			t.Fatal(x)
		}
	}
	if run([]string{"doctor", "repair", "--all", "--run-id", id}, base, native, nil, io.Discard) == nil || run([]string{"doctor", "resume", id}, base, uuid.NewString(), nil, io.Discard) == nil {
		t.Fatal("changed route or scope")
	}
	data, err := os.ReadFile(productJoin(base, "doctor", id+".dpapi"))
	if err != nil || bytes.Contains(data, []byte("skills")) {
		t.Fatal("unprotected journal")
	}
	var b bytes.Buffer
	if run([]string{"doctor", "history"}, base, native, nil, &b) != nil || !strings.Contains(b.String(), id) {
		t.Fatal("history")
	}
}

type fakeRepair struct {
	value                    string
	writes, rollbacks        int
	denied, lost, concurrent bool
}

func (f *fakeRepair) Plan(doctorObservation) (repairPlan, error) {
	return repairPlan{Resource: "skills", Before: "old", Expected: "new"}, nil
}
func (f *fakeRepair) Allowed(repairPlan) bool            { return !f.denied }
func (f *fakeRepair) Version(repairPlan) (string, error) { return f.value, nil }
func (f *fakeRepair) Apply(p repairPlan, key uuid.UUID) error {
	f.writes++
	f.value = "new"
	if f.concurrent {
		f.value = "user"
	}
	if f.lost {
		return errors.New("private output")
	}
	return nil
}
func (f *fakeRepair) Restore(p repairPlan) error {
	f.rollbacks++
	f.value = "old"
	return nil
}
func TestDoctorReconcile(t *testing.T) {
	for _, mode := range []string{"false_success", "lost", "revoked", "cancel", "applied", "unknown", "concurrent", "rollback", "before_changed", "identity"} {
		t.Run(mode, func(t *testing.T) {
			base := t.TempDir()
			target := doctorTarget{base: base, dir: base, home: t.TempDir(), native: uuid.NewString()}
			if err := os.MkdirAll(target.records(), 0700); err != nil {
				t.Fatal(err)
			}
			f := &fakeRepair{value: "old", denied: mode == "revoked", lost: mode == "lost", concurrent: mode == "concurrent"}
			e := target.engine()
			e.driver = func(op string) repairDriver {
				if op == "skills" {
					return f
				}
				return nil
			}
			calls := 0
			e.check = func(op string) doctorObservation {
				o := doctorObservation{diagnosis: diagnosis{Operation: op, State: "failed"}}
				if op == "status" {
					o.State = "blocked"
					o.Code = "ACCESS_DENIED"
					return o
				}
				if op == "cli" {
					o.State = "ready"
					return o
				}
				calls++
				if mode == "before_changed" && calls == 2 {
					o.Reason = "drift"
				}
				if f.value == "new" && mode != "false_success" {
					o.State = "ready"
					if mode == "identity" {
						o.Actor = uuid.New()
					}
				}
				return o
			}
			j := repairJournal{Schema: 1, Identity: target.identity(), Plans: map[uuid.UUID]repairPlan{}, Run: repairRun{ID: uuid.New(), State: "running", Started: time.Now().Unix()}}
			for _, op := range []string{"status", "skills", "cli"} {
				j.Run.Items = append(j.Run.Items, repairItem{Key: uuid.New(), Operation: op, State: "pending"})
			}
			i := &j.Run.Items[1]
			if mode == "applied" || mode == "unknown" || mode == "rollback" {
				before := e.check("skills")
				i.Before = &before
				i.State = "applying"
				j.Plans[i.Key], _ = f.Plan(before)
				if mode != "unknown" {
					f.value = "new"
				}
				if mode == "rollback" {
					i.State = "rolling_back"
					i.Rollback = "pending"
				}
			}
			if err := e.persist(&j); err != nil {
				t.Fatal(err)
			}
			if mode == "cancel" {
				if err := target.runCommand([]string{"cancel", j.Run.ID.String()}, io.Discard); err != nil {
					t.Fatal(err)
				}
			}
			j, err := target.readRun(j.Run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err = e.execute(&j); err != nil {
				t.Fatal(err)
			}
			i = &j.Run.Items[1]
			if mode != "cancel" && (j.Run.Items[0].State != "authorization_required" || j.Run.Items[2].State != "healthy" || j.Run.State != "partial") {
				t.Fatal(j.Run)
			}
			switch mode {
			case "false_success", "identity", "rollback":
				if i.State != "failed" || f.value != "old" || i.Rollback != "restored" {
					t.Fatal(i)
				}
			case "applied", "lost":
				if i.State != "verified" || f.writes != map[string]int{"applied": 0, "lost": 1}[mode] {
					t.Fatal(i)
				}
			case "unknown":
				if f.writes != 0 || i.State != "unverified" {
					t.Fatal(i)
				}
			case "concurrent":
				if f.rollbacks != 0 || f.value != "user" || i.Rollback != "skipped_changed" {
					t.Fatal(i)
				}
			case "revoked", "before_changed", "cancel":
				if f.writes != 0 || i.State == "verified" {
					t.Fatal(i)
				}
			}
			if _, err := os.Stat(filepath.Join(target.records(), j.Run.ID.String()+".dpapi")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
