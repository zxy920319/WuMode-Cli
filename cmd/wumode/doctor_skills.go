package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Reuse the embedded inventory and exclusive publisher. The snapshot for
// missing files contains only manifest paths and digests, never home content.
type skillInstall struct{ home string }
type skillChange struct {
	skillRecord
	Old []byte
}

func skillVersion(files []skillRecord) string {
	data, _ := json.Marshal(files)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func (d skillInstall) Plan(o doctorObservation) (repairPlan, error) {
	r, err := inspectSkills(d.home, "")
	if err != nil {
		return repairPlan{}, err
	}
	var evidence []string
	for _, f := range r.Files {
		if f.Status != "current" {
			evidence = append(evidence, f.Path+":"+f.Status)
		}
	}
	if !slices.Equal(o.Evidence, evidence) {
		return repairPlan{}, modified
	}
	before := skillVersion(r.Files)
	var missing []skillChange
	for i, f := range r.Files {
		if f.Status == "current" {
			continue
		}
		if (f.Status != "missing" && f.Status != "previous") || f.Bundled == "" {
			return repairPlan{}, modified
		}
		c := skillChange{skillRecord: f}
		if f.Status == "previous" {
			data, err := os.ReadFile(filepath.Join(d.home, ".agents", "skills", filepath.FromSlash(f.Path)))
			if err != nil || skillDigest(data) != f.Installed || len(data) > 1<<18 {
				return repairPlan{}, modified
			}
			c.Old = data
		}
		missing = append(missing, c)
		r.Files[i].Status = "current"
		r.Files[i].Installed = f.Bundled
	}
	if len(missing) == 0 {
		return repairPlan{}, invalid
	}
	raw, _ := json.Marshal(missing)
	return repairPlan{Resource: "skills", Before: before, Expected: skillVersion(r.Files), Snapshot: raw}, nil
}
func (d skillInstall) Version(p repairPlan) (string, error) {
	r, err := inspectSkills(d.home, "")
	if err != nil {
		return "", err
	}
	return skillVersion(r.Files), nil
}
func (d skillInstall) Allowed(p repairPlan) bool {
	return p.Resource == "skills" && filepath.IsAbs(d.home)
}
func skillSource(f skillChange) (name, file, content string, err error) {
	name, file, ok := strings.Cut(f.Path, "/")
	if !ok {
		return "", "", "", invalid
	}
	if name == "wumode" && file == skillFile {
		content = skillCurrent
	} else {
		data, e := modules.ReadFile("skills/" + f.Path)
		if e != nil {
			return "", "", "", invalid
		}
		content = string(data)
	}
	if skillDigest([]byte(content)) != f.Bundled {
		return "", "", "", modified
	}
	return
}
func (d skillInstall) Apply(p repairPlan, key uuid.UUID) error {
	var missing []skillChange
	if json.Unmarshal(p.Snapshot, &missing) != nil {
		return invalid
	}
	if v, err := d.Version(p); err != nil || v != p.Before {
		return modified
	}
	for i, f := range missing {
		name, file, content, err := skillSource(f)
		if err == nil {
			action := "install"
			if f.Status == "previous" {
				action = "update"
			}
			state, version, e := inspectFile(d.home, name, file, content)
			if e != nil || state != f.Status || version != f.Installed {
				err = modified
			} else {
				err = writeSkillFile(d.home, action, name, file, content, io.Discard)
			}
		}
		if err != nil {
			if rollbackErr := d.removeInstalled(missing[:i]); rollbackErr != nil {
				return rollbackErr
			}
			return err
		}
	}
	return nil
}
func (d skillInstall) Restore(p repairPlan) error {
	var missing []skillChange
	if json.Unmarshal(p.Snapshot, &missing) != nil {
		return invalid
	}
	if v, err := d.Version(p); err != nil || v != p.Expected {
		return modified
	}
	return d.removeInstalled(missing)
}
func (d skillInstall) removeInstalled(files []skillChange) error {
	root, err := os.OpenRoot(d.home)
	if err != nil {
		return err
	}
	defer root.Close()
	for i := len(files) - 1; i >= 0; i-- {
		f := files[i]
		name, file, content, err := skillSource(f)
		if err != nil {
			return err
		}
		state, _, err := inspectFile(d.home, name, file, content)
		if err != nil || state != "current" {
			return modified
		}
		path := filepath.Join(".agents", "skills", filepath.FromSlash(f.Path))
		staged := path + ".rollback-" + uuid.NewString()
		if err = root.Rename(path, staged); err != nil {
			return err
		}
		b, err := root.ReadFile(staged)
		if err != nil || string(b) != content {
			_ = root.Link(staged, path)
			return modified
		}
		if f.Status == "previous" {
			if skillDigest(f.Old) != f.Installed || !previousSkillFile(name, file, f.Old) {
				return modified
			}
			if err = publishExclusive(root, path, f.Old); err != nil {
				return err
			}
		}
		if err = root.Remove(staged); err != nil {
			return err
		}
	}
	return nil
}
