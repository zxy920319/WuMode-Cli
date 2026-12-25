package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestFindCheckoutReadsWuModeThenLegacyYAML(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "src", "pkg")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".witchup"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".witchup", "project.yaml"), []byte("project_slug: demo-hub\n"), 0600); err != nil {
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
