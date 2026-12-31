package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestVaultChecksOnlySelectedProduct(t *testing.T) {
	for _, separate := range []bool{false, true} {
		base := t.TempDir()
		dir := base
		id := uuid.New()
		name := id.String() + ".dpapi"
		target := filepath.Join(base, "other", "products", "vault", name)
		if separate {
			dir = deviceDir(base, id)
			target = filepath.Join(base, "other", "devices", id.String(), "other", "products", "vault", name)
		}
		p := profile{Origin: "https://fixture.example", Project: uuid.New()}
		src := productJoin(dir, "products", "vault", name)
		if err := save(src, profile{Origin: p.Origin, Token: strings.Repeat("x", 43), Native: id.String()}); err != nil {
			t.Fatal(err)
		}
		if p.prepareVault(base, dir, uuid.New(), separate) == nil {
			t.Fatal("wrong device")
		}
		for range 2 {
			if err := p.prepareVault(base, dir, id, separate); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatal("unexpected second binding")
		}
		if err := save(target, profile{Origin: "https://other.example"}); err != nil {
			t.Fatal(err)
		}
		if p.prepareVault(base, dir, id, separate) != nil {
			t.Fatal("read unrelated binding")
		}
		old, err := load(target)
		if err != nil || old.Origin != "https://other.example" {
			t.Fatal("unrelated profile changed")
		}
	}
}
