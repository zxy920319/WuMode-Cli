package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestDeckRejectsOtherImages(t *testing.T) {
	if deckSigner(0) {
		t.Fatal("empty provider")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{exe, filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")} {
		if checkDeckFile(t, name, "0.1.80") {
			t.Fatal("accepted unrelated executable", name)
		}
	}
}

func checkDeckFile(t *testing.T, path, version string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return officialDeck(f, version)
}

// Run against two independent, timestamped release directories. The verifier
// never executes these files or reads/writes a per-user enrollment.
func TestSignedDeckUpgrade(t *testing.T) {
	before, after := os.Getenv("WUMODE_TEST_DECK_FROM"), os.Getenv("WUMODE_TEST_DECK_TO")
	if before == "" && after == "" {
		t.Skip("requires signed release fixtures")
	}
	versions := []string{os.Getenv("WUMODE_TEST_VERSION_FROM"), os.Getenv("WUMODE_TEST_VERSION_TO")}
	if versions[0] == versions[1] {
		t.Fatal("need different releases")
	}
	for i, dir := range []string{before, after} {
		version := versions[i]
		host := filepath.Join(dir, "WuMode.exe")
		if !checkDeckFile(t, host, version) || checkDeckFile(t, host, versions[1-i]) {
			t.Fatal("wrong signed identity", version)
		}
		for _, n := range []string{"wumode-client.exe", "WuMode-File-Worker.exe"} {
			if checkDeckFile(t, filepath.Join(dir, n), version) {
				t.Fatal("accepted sibling", n)
			}
		}
		path := filepath.Join(t.TempDir(), "WuMode.exe")
		src, err := os.Open(host)
		if err != nil {
			t.Fatal(err)
		}
		dst, err := os.Create(path)
		if err != nil {
			src.Close()
			t.Fatal(err)
		}
		_, err = io.Copy(dst, src)
		src.Close()
		if err != nil {
			dst.Close()
			t.Fatal(err)
		}
		if _, err = dst.WriteAt([]byte("changed"), 4096); err != nil {
			dst.Close()
			t.Fatal(err)
		}
		if err = dst.Close(); err != nil {
			t.Fatal(err)
		}
		if checkDeckFile(t, path, version) {
			t.Fatal("accepted modified host")
		}
	}
}
