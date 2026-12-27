package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeckBrowserExchange(t *testing.T) {
	if os.Getenv("PAIR_TEST_PIPE") != "1" {
		t.Skip("started by Hub TestDeckBrowserPairing")
	}
	var fixture struct {
		Origin, Password, Project string
		Cert                      []byte
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(json.NewDecoder(os.Stdin).Decode(&fixture))
	if !strings.HasPrefix(fixture.Origin, "https://127.0.0.1:") {
		t.Fatal("not a loopback Hub")
	}
	cert, err := x509.ParseCertificate(fixture.Cert)
	must(err)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	old := http.DefaultTransport
	http.DefaultTransport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	defer func() { http.DefaultTransport = old }()
	for _, key := range []string{"CODEX_THREAD_ID", "WUMODE_SESSION_ID", "WITCHUP_SESSION_ID", "DSH_SESSION_ID"} {
		t.Setenv(key, "")
	}
	dir := t.TempDir()
	var secret [32]byte
	rand.Read(secret[:])
	poll := func() map[string]any {
		var out bytes.Buffer
		must(run([]string{"connect", fixture.Origin, "--deck-poll"}, dir, "", bytes.NewReader(secret[:]), &out))
		var reply map[string]any
		must(json.Unmarshal(out.Bytes(), &reply))
		return reply
	}
	if poll()["pending"] != true {
		t.Fatal("expected pending")
	}
	challenge := fmt.Sprintf("%x", sha256.Sum256(secret[:]))
	spki := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	data, err := json.Marshal(map[string]any{"link": fixture.Origin + "/owner/#connect=" + challenge, "fingerprint": challenge[:12], "password": fixture.Password, "spki": spki[:]})
	must(err)
	cmd := exec.CommandContext(t.Context(), "node", "pairing.browser.mjs")
	cmd.Stdin = bytes.NewReader(data)
	cmd.Stderr = os.Stderr
	must(cmd.Run())
	device, ok := poll()["device_id"].(string)
	if !ok || device == "" {
		t.Fatal("no installed device")
	}
	// Trust the disposable TLS server only in this test's local profile.
	path := devicePath(filepath.Join(productRoot(dir), "projects", fixture.Project))
	p, err := load(path)
	must(err)
	p.Roots = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fixture.Cert})
	must(save(path, p))
	var out bytes.Buffer
	must(run([]string{"projects", "--access-read-only"}, dir, uuid.NewString(), nil, &out))
	var rows []map[string]any
	must(json.Unmarshal(out.Bytes(), &rows))
	if len(rows) != 1 || rows[0]["device_id"] != device || rows[0]["project_id"] != fixture.Project || rows[0]["origin"] != fixture.Origin {
		t.Fatal("fresh session cannot see paired project")
	}
}
