package main

import (
	"errors"
	"testing"
)

func TestPromptProblem(t *testing.T) {
	for _, code := range []int{403, 409, 422} {
		if err := promptProblem(code); !errors.Is(err, coreHTTPError(code)) {
			t.Fatalf("lost status %d", code)
		}
	}
	for _, code := range []int{200, 401, 404, 503} {
		if promptProblem(code) != nil {
			t.Fatalf("unexpected mapping for %d", code)
		}
	}
}
