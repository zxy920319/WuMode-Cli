package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func manifestFixture() baselineManifest {
	return baselineManifest{
		ID: uuid.NewString(), Binding: strings.Repeat("a", 64), Ticket: strings.Repeat("b", 64), Content: strings.Repeat("c", 64), Created: time.Now().UTC(),
		Entries: map[string]string{strings.Repeat("d", 64): strings.Repeat("e", 64)},
	}
}

func TestManifestNoImplicitWrites(t *testing.T) {
	dir := t.TempDir()
	m := manifestFixture()
	if _, err := ReadManifest(dir, m.ID, m.Binding); err == nil {
		t.Fatal("missing record accepted")
	}
	if err := ForgetManifest(dir, m.ID); err == nil {
		t.Fatal("missing file deleted")
	}
	for _, bad := range []string{"", "..", "../outside", `..\outside`, m.ID + "/other", "{" + m.ID + "}", uuid.Nil.String()} {
		if _, err := ReadManifest(dir, bad, m.Binding); err == nil || ForgetManifest(dir, bad) == nil {
			t.Fatal("invalid id accepted")
		}
		invalidID := m
		invalidID.ID = bad
		if SaveManifest(dir, invalidID) == nil {
			t.Fatal("invalid id saved")
		}
	}
	for _, invalid := range []func(*baselineManifest){
		func(m *baselineManifest) { m.Entries = map[string]string{"ticket text": m.Binding} },
		func(m *baselineManifest) { m.Entries = map[string]string{m.Ticket: "private text"} },
		func(m *baselineManifest) { m.Ticket = "OLD-17" },
		func(m *baselineManifest) { m.Content = strings.Repeat("F", 64) },
		func(m *baselineManifest) { m.Binding = "synthetic-native" },
		func(m *baselineManifest) { m.Created = time.Now().Add(time.Hour) },
		func(m *baselineManifest) { m.Created = time.Now().Add(-baselineLifetime) },
	} {
		bad := m
		invalid(&bad)
		if SaveManifest(dir, bad) == nil {
			t.Fatal("malformed record saved")
		}
	}
	if runtime.GOOS != "windows" && SaveManifest(dir, m) == nil {
		t.Fatal("saved without protection")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("unexpected filesystem write")
	}
}
func TestManifestDPAPI(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires DPAPI")
	}
	dir := t.TempDir()
	m := manifestFixture()
	if err := SaveManifest(dir, m); err != nil {
		t.Fatal("save", err)
	}
	if SaveManifest(dir, m) == nil {
		t.Fatal("baseline ID reused")
	}
	base := filepath.Join(dir, baselineDirectory)
	assertFile := func() []byte {
		t.Helper()
		files, err := os.ReadDir(base)
		if err != nil || len(files) != 1 || files[0].Name() != baselineName(m.ID) {
			t.Fatal("unexpected storage layout")
		}
		raw, err := os.ReadFile(filepath.Join(base, files[0].Name()))
		if err != nil || len(raw) == 0 {
			t.Fatal("missing ciphertext")
		}
		for _, s := range []string{"Entries", "Binding", m.ID, m.Binding, m.Content, m.Ticket} {
			if bytes.Contains(raw, []byte(s)) {
				t.Fatal("manifest is readable on disk")
			}
		}
		return raw
	}
	raw := assertFile()
	for range 2 {
		got, err := ReadManifest(dir, m.ID, m.Binding)
		if err != nil || !reflect.DeepEqual(got, m) {
			t.Fatal("round trip")
		}
		got.Entries[m.Content] = m.Ticket
	}
	if got, err := ReadManifest(dir, m.ID, strings.Repeat("f", 64)); err == nil || !reflect.DeepEqual(got, baselineManifest{}) {
		t.Fatal("binding mismatch leaked manifest")
	}
	if !bytes.Equal(raw, assertFile()) {
		t.Fatal("read changed persisted state")
	}
	other := uuid.NewString()
	if err := os.WriteFile(filepath.Join(base, baselineName(other)), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir, other, m.Binding); err == nil {
		t.Fatal("renamed protected data accepted")
	}
	if err := ForgetManifest(dir, other); err != nil {
		t.Fatal(err)
	}
	raw[len(raw)/2] ^= 1
	if err := os.WriteFile(filepath.Join(base, baselineName(m.ID)), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadManifest(dir, m.ID, m.Binding); err == nil || got.ID != "" {
		t.Fatal("modified record accepted")
	}
	if err := ForgetManifest(dir, m.ID); err != nil {
		t.Fatal("damaged record cannot be forgotten", err)
	}
	files, err := os.ReadDir(base)
	if err != nil || len(files) > 0 {
		t.Fatal("incomplete cleanup")
	}
	if err := SaveManifest(dir, manifestFixture()); err != nil {
		t.Fatal("store unusable after clearing")
	}
}

func TestManifestRetention(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires DPAPI")
	}
	dir := t.TempDir()
	other := manifestFixture()
	other.Ticket = strings.Repeat("f", 64)
	if err := SaveManifest(dir, other); err != nil {
		t.Fatal(err)
	}
	expired := manifestFixture()
	expired.Created = expired.Created.Add(-baselineLifetime)
	data, _ := json.Marshal(expired)
	sealed, err := protect(data, false)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, baselineDirectory, baselineName(expired.ID))
	if err = os.WriteFile(path, sealed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadManifest(dir, expired.ID, expired.Binding); err == nil {
		t.Fatal("expired manifest accepted")
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal("read removed expired record")
	}
	var items []baselineManifest
	for i := range 5 {
		m := manifestFixture()
		m.Created = m.Created.Add(time.Duration(i-5) * time.Hour)
		if i%2 == 1 {
			m.Binding = strings.Repeat("9", 64)
		}
		if err := SaveManifest(dir, m); err != nil {
			t.Fatal(err)
		}
		items = append(items, m)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("expired data not pruned")
	}
	for i, m := range items {
		_, err := ReadManifest(dir, m.ID, m.Binding)
		if (err == nil) != (i >= 2) {
			t.Fatal("wrong age retained", i)
		}
	}
	if _, err := ReadManifest(dir, other.ID, other.Binding); err != nil {
		t.Fatal("pruned another ticket")
	}
	files, err := os.ReadDir(filepath.Join(dir, baselineDirectory))
	if err != nil || len(files) != 4 {
		t.Fatal("unexpected retained count")
	}
	if err := ForgetManifest(dir, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir, other.ID, other.Binding); err == nil {
		t.Fatal("forgotten manifest returned")
	}
}

func TestManifestBusyWriter(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires DPAPI")
	}
	dir := t.TempDir()
	m := manifestFixture()
	if err := SaveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	unlock, err := relocationLock(dir, baselineDirectory)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	next := manifestFixture()
	if SaveManifest(dir, next) == nil || ForgetManifest(dir, m.ID) == nil {
		t.Fatal("parallel mutation accepted")
	}
	if got, err := ReadManifest(dir, m.ID, m.Binding); err != nil || !reflect.DeepEqual(got, m) {
		t.Fatal("failed write changed previous baseline")
	}
	if _, err := ReadManifest(dir, next.ID, next.Binding); err == nil {
		t.Fatal("uncommitted baseline escaped")
	}
}

func TestManifestRefusesRedirectedDirectory(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires DPAPI")
	}
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, baselineDirectory)); err != nil {
		t.Skip("symlink creation unavailable")
	}
	m := manifestFixture()
	if SaveManifest(dir, m) == nil {
		t.Fatal("accepted redirected directory")
	}
	if files, err := os.ReadDir(outside); err != nil || len(files) != 0 {
		t.Fatal("escaped user directory")
	}
}
