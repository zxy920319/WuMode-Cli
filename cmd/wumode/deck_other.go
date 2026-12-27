//go:build !windows

package main

func deckInventory() deckStatus {
	return deckStatus{Installation: "unsupported", Process: "unknown"}
}
