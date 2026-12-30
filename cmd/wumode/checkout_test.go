package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestFindCheckoutReadsWuModeYAML(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "src", "pkg")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".wumode"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".wumode", "project.yaml"), []byte("project_slug: demo-hub\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := findCheckout(nested)
	if err != nil || got.Slug != "demo-hub" || got.Root != root {
		t.Fatalf("%+v %v", got, err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".wumode"), 0700); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if err := os.WriteFile(filepath.Join(root, ".wumode", "project.yaml"), []byte("project_id: "+id.String()+"\nproject_slug: demo-hub\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = findCheckout(nested)
	if err != nil || got.ID != id || got.Slug != "demo-hub" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestRemoteMatchesGitHubForms(t *testing.T) {
	name := "zxy920319/WuMode-Deck"
	for _, raw := range []string{
		"https://github.com/zxy920319/WuMode-Deck.git",
		"https://github.com/zxy920319/WuMode-Deck",
		"https://github.com/zxy920319/WuMode-Deck/",
		"git@github.com:zxy920319/WuMode-Deck.git",
		"ssh://git@github.com/zxy920319/WuMode-Deck.git",
	} {
		if !remoteMatches(raw, name) {
			t.Fatalf("rejected %s", raw)
		}
	}
	if remoteMatches("https://example.com/zxy920319/WuMode-Deck.git", name) || remoteMatches("https://github.com/other/WuMode-Deck.git", name) {
		t.Fatal("accepted unbound remote")
	}
	if remoteMatches("https://github.com/zxy920319/Witchup.git", name) {
		t.Fatal("retired remote accepted")
	}
}

func TestFindCheckoutFallsBackToGitRemoteWithoutYAML(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	nested := filepath.Join(root, "cmd", "app")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init"},
		{"remote", "add", "origin", "https://github.com/zxy920319/WuMode-Deck.git"},
	} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	got, err := findCheckout(nested)
	if err != nil {
		t.Fatalf("expected git fallback checkout, got %v", err)
	}
	if got.Root != root || got.Path != "" || got.ID != uuid.Nil || got.Slug != "" {
		t.Fatalf("unexpected checkout: %+v", got)
	}
	if got.Remote != "https://github.com/zxy920319/WuMode-Deck.git" {
		t.Fatalf("unexpected remote: %q", got.Remote)
	}
}

func TestFindCheckoutReturnsNoCheckoutWithoutYAMLOrGitRemote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	cmd := exec.Command("git", "-C", root, "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if _, err := findCheckout(root); err != errNoCheckout {
		t.Fatalf("expected errNoCheckout, got %v", err)
	}
}

func TestReadProjectYAMLRejectsBadSlug(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.yaml")
	if err := os.WriteFile(path, []byte("project_slug: Not Valid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readProjectYAML(path); err == nil {
		t.Fatal("accepted invalid slug")
	}
}
