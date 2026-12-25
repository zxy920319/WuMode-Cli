package main

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestProtocolVersionPrefersWuModeThenLegacy(t *testing.T) {
	h := make(http.Header)
	h.Set(legacyVersionHeader, "1")
	if protocolVersion(h) != "1" {
		t.Fatal(protocolVersion(h))
	}
	h.Set(versionHeader, "1")
	h.Set(legacyVersionHeader, "2")
	if protocolVersion(h) != "1" {
		t.Fatal(protocolVersion(h))
	}
}

func TestRemoteContractAcceptsLegacyVersionHeader(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(versionHeader) != remote.Version || r.Header.Get(legacyVersionHeader) != remote.Version {
			t.Error("missing protocol version headers")
		}
		w.Header().Set(legacyVersionHeader, remote.Version)
		json.NewEncoder(w).Encode(map[string]any{"device_id": uuid.New(), "session_id": uuid.New()})
	}))
	defer server.Close()
	p := profile{Origin: server.URL, Project: uuid.New(), Native: "native", Token: "fixture", Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	if _, err := p.call("status", remote.Request{}); err != nil {
		t.Fatal(err)
	}
}
