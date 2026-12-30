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
	var missing []skillRecord
	for i, f := range r.Files {
		if f.Status == "current" {
			continue
		}
		if f.Status != "missing" || f.Bundled == "" {
			return repairPlan{}, modified
		}
		missing = append(missing, f)
		r.Files[i].Status = "current"
		r.Files[i].Installed = f.Bundled
	}
	if len(missing) == 0 {
		return repairPlan{}, invalid
	}
	raw, _ := json.Marshal(missing)
	return repairPlan{"skills", before, skillVersion(r.Files), raw}, nil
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
func skillSource(f skillRecord) (name, file, content string, err error) {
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
	var missing []skillRecord
	if json.Unmarshal(p.Snapshot, &missing) != nil {
		return invalid
	}
	if v, err := d.Version(p); err != nil || v != p.Before {
		return modified
	}
	for i, f := range missing {
		name, file, content, err := skillSource(f)
		if err == nil {
			err = writeSkillFile(d.home, "install", name, file, content, io.Discard)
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
	var missing []skillRecord
	if json.Unmarshal(p.Snapshot, &missing) != nil {
		return invalid
	}
	if v, err := d.Version(p); err != nil || v != p.Expected {
		return modified
	}
	return d.removeInstalled(missing)
}
func (d skillInstall) removeInstalled(files []skillRecord) error {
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
		if err = root.Remove(staged); err != nil {
			return err
		}
	}
	return nil
}
