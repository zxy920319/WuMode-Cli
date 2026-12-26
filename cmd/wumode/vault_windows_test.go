package main

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestVaultCompatibilityOnlyLinksMatchingProduct(t *testing.T) {
	for _, separate := range []bool{false, true} {
		base := t.TempDir()
		dir := base
		id := uuid.New()
		name := id.String() + ".dpapi"
		target := legacyJoin(base, "products", "vault", name)
		if separate {
			dir = deviceDir(base, id)
			target = legacyJoin(base, "devices", id.String(), legacyFolder, "products", "vault", name)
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
		a, err := os.Stat(src)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Stat(target)
		if err != nil || !os.SameFile(a, b) {
			t.Fatal("expected one protected file")
		}
		if err := save(target, profile{Origin: "https://other.example"}); err != nil {
			t.Fatal(err)
		}
		if p.prepareVault(base, dir, id, separate) == nil {
			t.Fatal("overwrote conflict")
		}
		old, err := load(target)
		if err != nil || old.Origin != "https://other.example" {
			t.Fatal("legacy profile changed")
		}
	}
}
