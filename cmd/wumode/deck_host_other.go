//go:build !windows

package main

import (
	"errors"

	"github.com/google/uuid"
)

func verifiedDeck(string, bool) (string, func(), error) {
	return "", nil, errors.New("Deck requires Windows")
}
func deckReceipt(string, uuid.UUID, []byte) ([]byte, error) { return nil, deckUnavailable }
func deckDataRoot() (string, error)                         { return "", deckUnavailable }
