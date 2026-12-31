package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPairingWithoutSession(t *testing.T) {
	for _, key := range []string{"CODEX_THREAD_ID", "WUMODE_SESSION_ID", "DSH_SESSION_ID"} {
		t.Setenv(key, "")
	}
	dir := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"connect", "https\\://example.org", "main\\"}, dir, "", strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Fatalf("bad origin: %v", err)
	}
	device := uuid.New()
	var pickups, confirms atomic.Int32
	receipt := uuid.New()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["ReceiptVersion"] != float64(1) {
			t.Error("receipt required")
			return
		}
		if body["Acknowledge"] != nil {
			if body["Acknowledge"] != receipt.String() {
				t.Error("wrong confirmation")
			}
			if confirms.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
			json.NewEncoder(w).Encode(map[string]bool{"confirmed": true})
			return
		}
		if body["Branch"] != "unbound" || body["Path"] != "wumode://unbound" || body["Native"] == "" {
			t.Error("unexpected checkout or missing pairing identity")
		}
		raw, err := hex.DecodeString(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || len(raw) != 32 {
			t.Error("verifier")
		}
		if bytes.Equal(raw, bytes.Repeat([]byte{1}, 32)) {
			w.WriteHeader(404)
			return
		}
		if !strings.Contains(r.URL.Path, "/connect") {
			t.Error("route")
		}
		pickups.Add(1)
		json.NewEncoder(w).Encode(bundle{Receipt: receipt, Device: device, Hub: map[uuid.UUID]string{uuid.New(): "test-only"}})
	}))
	defer server.Close()
	old := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = old }()
	poll := []string{"connect", server.URL, "--deck-poll"}
	if err := run(poll, dir, "", bytes.NewReader([]byte{1}), &out); err == nil {
		t.Fatal("short verifier")
	}
	if err := run(poll, dir, "", bytes.NewReader(bytes.Repeat([]byte{1}, 32)), &out); err != nil || out.String() != "{\"pending\":true}\n" {
		t.Fatalf("pending: %v", err)
	}
	out.Reset()
	// Only Windows implements protected profile storage. Other platforms
	// must refuse installation without reporting success or exposing tokens.
	checkInstall := func(err error) {
		t.Helper()
		if strings.Contains(out.String(), "test-only") {
			t.Fatal("credential printed")
		}
		installed := strings.Contains(out.String(), device.String())
		if runtime.GOOS != "windows" {
			if err == nil || !strings.Contains(err.Error(), "storage unavailable") || installed {
				t.Fatalf("unprotected install: %v", err)
			}
			return
		}
		if err != nil || !installed {
			t.Fatalf("install: %v", err)
		}
	}
	pollAgain := func() error { return run(poll, dir, "", bytes.NewReader(bytes.Repeat([]byte{2}, 32)), &out) }
	result := pollAgain()
	if runtime.GOOS == "windows" {
		if result != nil || !strings.Contains(out.String(), "retry") {
			t.Fatal("lost ack")
		}
		out.Reset()
		result = pollAgain()
		if pickups.Load() != 1 || confirms.Load() != 2 {
			t.Fatal("repeated install")
		}
		checkInstall(result)
		out.Reset()
		checkInstall(pollAgain())
		if pickups.Load() != 1 {
			t.Fatal("lost stdout caused new pickup")
		}
		if run([]string{"connect", server.URL, "--deck-finish"}, dir, "", bytes.NewReader(bytes.Repeat([]byte{2}, 32)), &out) != nil {
			t.Fatal("cleanup")
		}
	} else {
		checkInstall(result)
	}
	out.Reset()
	checkInstall(pairDevice(t.TempDir(), []string{server.URL}, nil, &out, func(link string) error {
		prefix := server.URL + "/owner/#connect="
		challenge := strings.TrimPrefix(link, prefix)
		if len(challenge) != sha256.Size*2 || !strings.Contains(out.String(), challenge[:12]) {
			return fmt.Errorf("fingerprint mismatch")
		}
		return nil
	}))
	if strings.Contains(out.String(), "Open this link") {
		t.Fatal("browser callback failed")
	}
}
