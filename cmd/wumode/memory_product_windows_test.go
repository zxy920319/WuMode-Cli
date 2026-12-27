package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Hub's opt-in cross-repository test passes synthetic profiles on a pipe.
// Install only inside an empty directory adjacent to this disposable test exe.
func TestMemoryFixtureProfiles(t *testing.T) {
	if os.Getenv("WUMODE_TEST_MEMORY_FIXTURE") != "1" {
		t.Skip("requires isolated Hub fixture")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(filepath.Dir(exe), "empty-config")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Origin string
		Roots  []byte
		Bundle bundle
	}
	if json.NewDecoder(os.Stdin).Decode(&cfg) != nil || !strings.HasPrefix(cfg.Origin, "https://127.0.0.1:") || len(cfg.Roots) == 0 {
		t.Fatal("invalid fixture")
	}
	if cfg.Bundle.Vault != "" {
		id := cfg.Bundle.Device.String()
		p := profile{Origin: cfg.Origin, Native: id, Token: cfg.Bundle.Vault, Roots: cfg.Roots}
		if err := save(productJoin(root, "products", "vault", id+".dpapi"), p); err != nil {
			t.Fatal(err)
		}
	}
	for id, token := range cfg.Bundle.Hub {
		slot := filepath.Join(productRoot(root), "projects", id.String())
		p := profile{Origin: cfg.Origin, Project: id, Token: token, Roots: cfg.Roots}
		if err := save(devicePath(slot), p); err != nil {
			t.Fatal(err)
		}
		p.Native = cfg.Bundle.Device.String()
		p.Token = cfg.Bundle.Memory[id]
		if err := save(filepath.Join(productRoot(root), "products", "memory", id.String()+".dpapi"), p); err != nil {
			t.Fatal(err)
		}
	}
}
