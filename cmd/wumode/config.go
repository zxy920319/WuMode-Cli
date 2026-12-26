package main

import (
	"os"
	"path/filepath"
)

const productFolder = "WuMode"
const legacyFolder = "Witchup"

func productRoot(base string) string {
	return filepath.Join(base, productFolder)
}

func legacyRoot(base string) string {
	return filepath.Join(base, legacyFolder)
}

func productJoin(base string, elem ...string) string {
	return filepath.Join(append([]string{productRoot(base)}, elem...)...)
}

func legacyJoin(base string, elem ...string) string {
	return filepath.Join(append([]string{legacyRoot(base)}, elem...)...)
}

// existingJoin prefers a WuMode path and falls back to the previous Witchup
// location so current device credentials keep working.
func existingJoin(base string, elem ...string) string {
	current := productJoin(base, elem...)
	if _, err := os.Lstat(current); !os.IsNotExist(err) {
		return current
	}
	legacy := legacyJoin(base, elem...)
	if _, err := os.Lstat(legacy); err == nil {
		return legacy
	}
	return current
}

// writeJoin always returns the WuMode location. New credentials are stored
// there even when a previous Witchup file is still readable.
func writeJoin(base string, elem ...string) string {
	return productJoin(base, elem...)
}

func productRoots(base string) []string {
	return []string{productRoot(base), legacyRoot(base)}
}
