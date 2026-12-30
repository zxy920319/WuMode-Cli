package main

import (
	"golang.org/x/sys/windows/registry"
	"os"
	"testing"
)

func TestMSIResolution(t *testing.T) {
	const root = "C:\\Users\\Owner\\AppData\\Local"
	current := deckMSI{version: "0.1.75"}
	for _, tc := range []struct {
		name         string
		current      *deckMSI
		status, path string
	}{
		{"versioned", &current, "registered", root + "\\Programs\\WuMode 0.1.75\\WuMode.exe"},
		{"missing", nil, "not_installed", ""},
		{"invalid version", &deckMSI{version: "0.1.75\\..\\x"}, "incomplete", ""},
		{"missing value", &deckMSI{}, "incomplete", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := func(key string) (deckMSI, error) {
				switch key {
				case "WuMode042":
					if tc.current != nil {
						return *tc.current, nil
					}
				default:
					t.Fatal(key)
				}
				return deckMSI{}, registry.ErrNotExist
			}
			var host string
			got := resolveDeck(root, read, func(p string) string { host = p; return "not_running" })
			if got.Installation != tc.status || host != tc.path || (tc.path != "" && got.Process != "not_running") {
				t.Fatal(got, host)
			}
		})
	}
	got := resolveDeck(root, func(string) (deckMSI, error) { return deckMSI{}, os.ErrPermission }, func(string) string { t.Fatal("lookup"); return "" })
	if got.Installation != "unknown" {
		t.Fatal(got)
	}
}
