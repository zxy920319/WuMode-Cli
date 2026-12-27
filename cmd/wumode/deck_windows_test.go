package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeckInventory(t *testing.T) {
	for _, tc := range []struct{ dir, manifest, worker string }{
		{"", "0.1.67", "0.1.67"},
		{"C:\\Deck", "0.1.67", "0.1.66"},
		{"C:\\Deck", "private", "private"},
		{"C:\\Deck\\..\\bin", "0.1.67", "0.1.67"},
		{"\\\\server\\share", "0.1.67", "0.1.67"},
	} {
		got := registeredDeck(tc.dir, tc.manifest, tc.worker, func(string) string { t.Fatal("untrusted path"); return "" })
		if got.Installation != "incomplete" || got.Version != "" || got.Process != "unknown" {
			t.Fatal(got)
		}
	}
	for _, state := range []string{"running", "not_running", "unknown"} {
		got := registeredDeck("C:\\Private\\", "0.1.67", "0.1.67", func(path string) string {
			if path != "C:\\Private\\WuMode.exe" {
				t.Fatal(path)
			}
			return state
		})
		b, _ := json.Marshal(got)
		if strings.Contains(string(b), "Private") || got.Process != state || got.Version != "0.1.67" || got.Installation != "registered" {
			t.Fatal(got)
		}
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if deckProcess(path) != "running" || deckProcess(filepath.Join(t.TempDir(), filepath.Base(path))) == "running" {
		t.Fatal("must match image, not just basename")
	}
}
