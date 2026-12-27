package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Baselines contain only opaque digests. The caller confirms the viewed
// content and derives the current binding before entering this store.
type baselineManifest struct {
	ID, Binding, Ticket, Content string
	Created                      time.Time
	Entries                      map[string]string
}

const baselineDirectory = "context-baselines-v1"
const baselineLifetime = 7 * 24 * time.Hour
const baselineBytes = 1 << 20

var baselineDigest = regexp.MustCompile("^[0-9a-f]{64}$")
var baselineFile = regexp.MustCompile("^[0-9a-f]{64}[.]dpapi$")

func baselineName(id string) string {
	return fmt.Sprintf("%x.dpapi", sha256.Sum256([]byte("context-baseline/v1/"+id)))
}

func validBaselineID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u.Version() == 4 && u.Variant() == uuid.RFC4122 && u.String() == id
}
func (m baselineManifest) valid() bool {
	if !validBaselineID(m.ID) || !baselineDigest.MatchString(m.Binding) || !baselineDigest.MatchString(m.Ticket) || !baselineDigest.MatchString(m.Content) || m.Created.IsZero() || m.Entries == nil {
		return false
	}
	for k, v := range m.Entries {
		if !baselineDigest.MatchString(k) || !baselineDigest.MatchString(v) {
			return false
		}
	}
	return true
}
func (m baselineManifest) live(now time.Time) bool {
	return !m.Created.After(now) && now.Sub(m.Created) < baselineLifetime
}

// All file operations are relative to the dedicated directory handle.
// Never create any directory, lock or usage timestamp on a read.
func openBaselines(dir string, create bool) (*os.Root, error) {
	if runtime.GOOS != "windows" || dir == "" {
		return nil, invalid
	}
	parent, err := os.OpenRoot(dir)
	if err != nil {
		return nil, invalid
	}
	defer parent.Close()
	info, err := parent.Lstat(baselineDirectory)
	if create && os.IsNotExist(err) {
		if parent.Mkdir(baselineDirectory, 0700) != nil {
			return nil, invalid
		}
	} else if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, invalid
	}
	root, err := parent.OpenRoot(baselineDirectory)
	if err != nil {
		return nil, invalid
	}
	return root, nil
}

func decodeBaseline(root *os.Root, name string) (baselineManifest, error) {
	var zero baselineManifest
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > baselineBytes {
		return zero, invalid
	}
	f, err := root.Open(name)
	if err != nil {
		return zero, invalid
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, baselineBytes+1))
	if err != nil || len(data) > baselineBytes {
		return zero, invalid
	}
	plain, err := protect(data, true)
	defer clear(plain)
	var m baselineManifest
	if err != nil || json.Unmarshal(plain, &m) != nil || !m.valid() || baselineName(m.ID) != name {
		return zero, invalid
	}
	return m, nil
}

func ReadManifest(dir, id, binding string) (baselineManifest, error) {
	var zero baselineManifest
	if !validBaselineID(id) || !baselineDigest.MatchString(binding) {
		return zero, invalid
	}
	root, err := openBaselines(dir, false)
	if err != nil {
		return zero, invalid
	}
	defer root.Close()
	m, err := decodeBaseline(root, baselineName(id))
	if err != nil || m.Binding != binding || !m.live(time.Now()) {
		return zero, invalid
	}
	return m, nil
}

// Prune only recognized, authenticated manifests. Corrupt records cannot
// be read but can still be explicitly forgotten using the corresponding ID.
func baselinePruning(root *os.Root, m baselineManifest, now time.Time) ([]string, error) {
	dir, err := root.Open(".")
	if err != nil {
		return nil, invalid
	}
	defer dir.Close()
	files, err := dir.ReadDir(-1)
	if err != nil {
		return nil, invalid
	}
	type saved struct {
		name    string
		created time.Time
	}
	var stale []string
	var same []saved
	for _, f := range files {
		if !baselineFile.MatchString(f.Name()) {
			continue
		}
		old, err := decodeBaseline(root, f.Name())
		if err != nil {
			continue
		}
		if !now.Before(old.Created.Add(baselineLifetime)) {
			stale = append(stale, f.Name())
			continue
		}
		if old.Ticket == m.Ticket {
			same = append(same, saved{f.Name(), old.Created})
		}
	}
	slices.SortFunc(same, func(a, b saved) int { return b.created.Compare(a.created) })
	if len(same) >= 3 {
		if m.Created.Before(same[2].created) {
			return nil, invalid
		}
		for _, old := range same[2:] {
			stale = append(stale, old.name)
		}
	}
	return stale, nil
}

func SaveManifest(dir string, m baselineManifest) error {
	now := time.Now()
	if !m.valid() || !m.live(now) {
		return invalid
	}
	plain, err := json.Marshal(m)
	if err != nil {
		return invalid
	}
	defer clear(plain)
	sealed, err := protect(plain, false)
	if err != nil || len(sealed) == 0 || len(sealed) > baselineBytes {
		return invalid
	}
	root, err := openBaselines(dir, true)
	if err != nil {
		return invalid
	}
	defer root.Close()
	unlock, err := relocationLock(dir, baselineDirectory)
	if err != nil {
		return invalid
	}
	defer unlock()
	name := baselineName(m.ID)
	if _, err = root.Lstat(name); !os.IsNotExist(err) {
		return invalid
	}
	stale, err := baselinePruning(root, m, now)
	if err != nil {
		return invalid
	}
	temp := "." + uuid.NewString() + ".tmp"
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return invalid
	}
	defer root.Remove(temp)
	_, err = f.Write(sealed)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil {
		return invalid
	}
	// A hard link publishes the complete encrypted record without replacing
	// an existing ID. A failed publication never evicts a prior baseline.
	if root.Link(temp, name) != nil {
		return invalid
	}
	for _, old := range stale {
		if root.Remove(old) != nil {
			root.Remove(name)
			return invalid
		}
	}
	return nil
}

// Offline erasure needs no access to the prior ticket or even a working
// decryptor. Only the canonical random identifier selects a file.
func ForgetManifest(dir, id string) error {
	if !validBaselineID(id) {
		return invalid
	}
	root, err := openBaselines(dir, false)
	if err != nil {
		return invalid
	}
	defer root.Close()
	unlock, err := relocationLock(dir, baselineDirectory)
	if err != nil {
		return invalid
	}
	defer unlock()
	name := baselineName(id)
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || root.Remove(name) != nil {
		return invalid
	}
	return nil
}
