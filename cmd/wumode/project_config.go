package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

const (
	projectConfigSchemaVersion = 1
	projectConfigLimit         = 64 << 10
)

var errProjectConfigExists = errors.New("project config already exists")

// projectConfig is local project identity, never a credential. Tokens and
// device profiles stay in the user config directory.
type projectConfig struct {
	ProjectKey    string `json:"project_key,omitempty"`
	SchemaVersion int    `json:"schema_version"`
	HubURL        string `json:"hub_url"`
	ProjectID     string `json:"project_id"`
	Slug          string `json:"slug,omitempty"`
}

func (c projectConfig) projectID() (uuid.UUID, error) {
	id, err := uuid.Parse(c.ProjectID)
	if err != nil || id == uuid.Nil || id.String() != c.ProjectID {
		return uuid.Nil, invalid
	}
	return id, nil
}

func (c projectConfig) validate() error {
	if c.SchemaVersion != projectConfigSchemaVersion || !validOrigin(c.HubURL) {
		return invalid
	}
	if _, err := c.projectID(); err != nil {
		return err
	}
	if c.ProjectKey != "" && !briefKey.MatchString(c.ProjectKey) {
		return invalid
	}
	if c.Slug != "" && !validSlug(c.Slug) {
		return invalid
	}
	return nil
}

func parseProjectConfig(raw []byte) (projectConfig, error) {
	var config projectConfig
	if len(raw) == 0 || len(raw) > projectConfigLimit {
		return config, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&config) != nil || decoder.Decode(new(any)) != io.EOF {
		return projectConfig{}, invalid
	}
	if config.validate() != nil {
		return projectConfig{}, invalid
	}
	return config, nil
}

func readProjectConfig(path string) (projectConfig, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > projectConfigLimit {
		return projectConfig{}, invalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return projectConfig{}, invalid
	}
	return parseProjectConfig(raw)
}

func projectConfigPath(root string) string {
	return filepath.Join(root, ".wumode", "config.json")
}

func sameProjectConfig(a, b projectConfig) bool {
	return a.SchemaVersion == b.SchemaVersion && a.HubURL == b.HubURL &&
		a.ProjectID == b.ProjectID && a.Slug == b.Slug
}

// writeProjectConfig publishes a complete file inside the selected checkout.
// It preserves an existing file unless replace is explicit and reports whether
// the file changed.
func writeProjectConfig(root string, config projectConfig, replace bool) (bool, error) {
	return mutateProjectConfig(root, config, replace, nil, false)
}

var errBindingChanged = errors.New("binding changed")

func mutateProjectConfig(root string, config projectConfig, replace bool, expected *projectConfig, unlink bool) (bool, error) {
	if config.validate() != nil || unlink && expected == nil {
		return false, invalid
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return false, invalid
	}
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return false, err
	}
	raw = append(raw, '\n')
	rootFS, err := os.OpenRoot(real)
	if err != nil {
		return false, err
	}
	defer rootFS.Close()
	dot, err := rootFS.Lstat(".wumode")
	if errors.Is(err, os.ErrNotExist) {
		if expected != nil {
			return false, errBindingChanged
		}
		if err = rootFS.Mkdir(".wumode", 0700); err != nil {
			return false, err
		}
	} else if err != nil || !dot.IsDir() || dot.Mode()&os.ModeSymlink != 0 {
		return false, invalid
	}
	dirFS, err := rootFS.OpenRoot(".wumode")
	if err != nil {
		return false, err
	}
	defer dirFS.Close()

	// Serialize cooperating writers while comparing and publishing this binding.
	lock, err := dirFS.OpenFile(".binding.lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, err
	}
	defer dirFS.Remove(".binding.lock")
	defer lock.Close()
	existingInfo, existingErr := dirFS.Lstat("config.json")
	existed := existingErr == nil
	if existingErr != nil && !errors.Is(existingErr, os.ErrNotExist) {
		return false, existingErr
	}
	if expected != nil && !existed {
		return false, errBindingChanged
	}
	if existed && (!existingInfo.Mode().IsRegular() || existingInfo.Size() > projectConfigLimit) {
		return false, invalid
	}
	if existed {
		old, readErr := dirFS.ReadFile("config.json")
		if readErr != nil {
			return false, readErr
		}
		oldConfig, parseErr := parseProjectConfig(old)
		if expected != nil && (parseErr != nil || !sameProjectConfig(oldConfig, *expected)) {
			return false, errBindingChanged
		}
		if unlink {
			if err := dirFS.Remove("config.json"); err != nil {
				return false, err
			}
			return true, nil
		}
		if parseErr == nil && sameProjectConfig(oldConfig, config) {
			return false, nil
		}
		if !replace {
			return false, errProjectConfigExists
		}
	}

	tmp := ".config-" + uuid.NewString() + ".tmp"
	f, err := dirFS.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return false, err
	}
	defer dirFS.Remove(tmp)
	_, writeErr := f.Write(raw)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	if closeErr := f.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		return false, writeErr
	}
	if existed {
		if err = dirFS.Rename(tmp, "config.json"); err != nil {
			return false, err
		}
		return true, nil
	}
	// The link publishes the complete file and fails if another init raced us.
	if err = dirFS.Link(tmp, "config.json"); err != nil {
		if errors.Is(err, os.ErrExist) {
			return false, errProjectConfigExists
		}
		return false, err
	}
	return true, nil
}
