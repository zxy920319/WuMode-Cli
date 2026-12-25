package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestInitiateNoSessionReturnsStructuredJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := initiateCommand(t.TempDir(), "", t.TempDir(), uuid.Nil, uuid.Nil, &buf); err != nil {
		t.Fatal(err)
	}
	var res initiateResult
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatalf("invalid json %q: %v", buf.String(), err)
	}
	if res.Status != "no_session" {
		t.Fatalf("expected no_session, got %+v", res)
	}
	if utf8.RuneCountInString(res.Pointer) > initiatePointerLimit {
		t.Fatalf("pointer too long: %d", utf8.RuneCountInString(res.Pointer))
	}
}

func TestValidateInitiateResultEnforcesStatusAndRuneLimit(t *testing.T) {
	if err := validateInitiateResult(initiateResult{Status: "bad", Pointer: "ok"}); err == nil {
		t.Fatal("expected error for invalid status")
	}
	// 801 CJK runes should fail without truncating.
	tooLong := strings.Repeat("规", initiatePointerLimit+1)
	if err := validateInitiateResult(initiateResult{Status: "ready", Pointer: tooLong}); err == nil {
		t.Fatal("expected error for pointer over 800 code points")
	}
	exactly := strings.Repeat("规", initiatePointerLimit)
	if err := validateInitiateResult(initiateResult{Status: "ready", Pointer: exactly}); err != nil {
		t.Fatalf("expected exactly 800 runes to pass, got %v", err)
	}
}

func TestClassifyNoAccessDistinguishesOfflineFromDenied(t *testing.T) {
	if got := classifyNoAccess(map[string]int{"timeout": 1}); got != "offline" {
		t.Fatalf("expected offline, got %s", got)
	}
	if got := classifyNoAccess(map[string]int{"probe_failed": 2}); got != "offline" {
		t.Fatalf("expected offline, got %s", got)
	}
	if got := classifyNoAccess(map[string]int{"access_denied": 1, "timeout": 1}); got != "denied" {
		t.Fatalf("expected denied when any denial exists, got %s", got)
	}
	if got := classifyNoAccess(map[string]int{"revoked_or_invalid": 1}); got != "denied" {
		t.Fatalf("expected denied, got %s", got)
	}
	if got := classifyNoAccess(map[string]int{}); got != "denied" {
		t.Fatalf("expected denied with no failures, got %s", got)
	}
}

func TestBuildReadyPointerIsShortAndContainsNoCharterBody(t *testing.T) {
	res := initiateResult{
		Status:              "ready",
		ProjectID:           "93ea1b09-0f6b-4435-aff5-eab5ce3fd341",
		ProjectSlug:         "witchup",
		DeviceID:            "11111111-1111-1111-1111-111111111111",
		Source:              "slug-map",
		InstructionRevision: "published-6",
		CharterRef:          initiateCharterRef,
	}
	pointer := buildReadyPointer(res)
	if n := utf8.RuneCountInString(pointer); n > initiatePointerLimit {
		t.Fatalf("pointer too long: %d", n)
	}
	if !strings.Contains(pointer, res.ProjectID) || !strings.Contains(pointer, initiateCharterRef) {
		t.Fatalf("missing key fields in pointer: %q", pointer)
	}
	for _, forbidden := range []string{"P01", "P04", "P09", "P12", "P13"} {
		if strings.Contains(pointer, forbidden) {
			t.Fatalf("pointer must not contain charter body marker %s", forbidden)
		}
	}
}
