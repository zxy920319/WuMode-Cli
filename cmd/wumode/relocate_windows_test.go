package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

func TestHubRelocate(t *testing.T) {
	dir := t.TempDir()
	native := uuid.NewString()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	pin := hubAnchor{Key: pub, Project: uuid.New(), Device: uuid.New(), Workspace: uuid.New(), Grant: uuid.New()}
	var credentials atomic.Int32
	endpoint := func(mode string) *httptest.Server {
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			setVersionHeader(w.Header(), remote.Version)
			if r.Header.Get("Authorization") != "" {
				credentials.Add(1)
			}
			if r.URL.Path == remote.Prefix+"origin-proof" {
				if len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("Cookie")) != 0 {
					t.Error("secret in probe")
				}
				var in struct{ Challenge []byte }
				if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Challenge) != 32 {
					t.Error("bad challenge")
				}
				if mode == "redirect" {
					http.Redirect(w, r, "https://localhost/", 307)
					return
				}
				if mode == "replay" {
					in.Challenge[0] ^= 1
				}
				k := priv
				if mode == "fake" {
					_, k, _ = ed25519.GenerateKey(rand.Reader)
				}
				sig := ed25519.Sign(k, append([]byte("wumode/origin/v1\x00https://"+r.Host+"\x00"), in.Challenge...))
				json.NewEncoder(w).Encode(map[string]any{"signature": sig})
				return
			}
			if mode == "unavailable" {
				w.WriteHeader(503)
				return
			}
			if mode == "restricted" {
				w.WriteHeader(403)
				return
			}
			if mode == "denied" {
				w.WriteHeader(401)
				return
			}
			if r.URL.Path == remote.Prefix+"memory-check" || r.URL.Path == remote.Prefix+"vault-check" {
				if r.Header.Get("Authorization") == "Bearer denied" {
					w.WriteHeader(403)
					return
				}
				scope := "memory:read"
				if r.URL.Path == remote.Prefix+"vault-check" {
					scope = "vault:manage"
				}
				json.NewEncoder(w).Encode(map[string]string{"scope": scope})
				return
			}
			a := pin
			if mode == "wrong-device" {
				a.Device = uuid.New()
			}
			if mode == "wrong-grant" {
				a.Grant = uuid.New()
			}
			data := map[string]any{"instance_key": a.Key, "grant_id": a.Grant, "workspace_id": a.Workspace, "project_id": a.Project, "expires_at": time.Now().Add(time.Hour)}
			var in remote.Request
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				t.Error("bad status")
			}
			if in.Kind == "move_candidates" {
				data["move_notice"] = moveNotice{Source: "https://" + r.Host, Request: in.Key, Until: time.Now().Add(time.Hour), Origins: []string{"https://first.example", "https://second.example"}}
			}
			ctx, _ := json.Marshal(data)
			json.NewEncoder(w).Encode(remote.Response{Device: a.Device, Session: uuid.MustParse(native), Context: ctx})
		}))
		t.Cleanup(s.Close)
		return s
	}
	original := endpoint("original")
	next := endpoint("target")
	slot := productJoin(dir, "projects", pin.Project.String())
	path := devicePath(slot)
	p := profile{Token: uuid.NewString(), Project: pin.Project, Origin: original.URL, Roots: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: original.Certificate().Raw})}
	if err := save(path, p); err != nil {
		t.Fatal(err)
	}
	other := devicePath(productJoin(writeDeviceDir(dir, uuid.New()), "projects", pin.Project.String()))
	if err := save(other, p); err != nil {
		t.Fatal(err)
	}
	snapshot := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	untouched := snapshot(other)
	runHub := func(expect string, args ...string) error {
		t.Helper()
		var buf bytes.Buffer
		err := run(append([]string{"--project", pin.Project.String(), "hub"}, args...), dir, native, nil, &buf)
		if (expect == "") != (err != nil) || !strings.Contains(buf.String(), expect) || strings.Contains(buf.String(), p.Token) {
			t.Fatalf("unexpected result for %s: %v", args[0], err)
		}
		return err
	}
	runHub("", "relocate", original.URL, next.URL, "--confirm")
	runHub("remembered", "remember", original.URL)
	runHub("updated", "discovery", "on")
	runHub("second.example", "discover")
	var live bytes.Buffer
	if err := run([]string{"--project", pin.Project.String(), "status"}, dir, native, nil, &live); err != nil || !strings.Contains(live.String(), "first.example") {
		t.Fatal("missing active notice")
	}
	runHub("updated", "discovery", "off")
	live.Reset()
	if err := run([]string{"--project", pin.Project.String(), "status"}, dir, native, nil, &live); err != nil || strings.Contains(live.String(), "first.example") {
		t.Fatal("discovery off")
	}
	original.Close()
	startCount := credentials.Load()
	runHub("verified_identity", "discover", next.URL, endpoint("fake").URL)
	if credentials.Load() != startCount {
		t.Fatal("secret sent to discovery candidate")
	}
	saved := snapshot(path)
	// A valid challenge cannot substitute for normal TLS trust.
	untrusted, _ := load(path)
	untrusted.Origin = next.URL
	untrusted.Roots = nil
	if _, e := verifyCandidate(untrusted); e == nil {
		t.Fatal("untrusted certificate accepted")
	}
	closed := endpoint("closed")
	closed.Close()
	runHub("", "relocate", original.URL, closed.URL, "--confirm")
	if snapshot(path) != saved {
		t.Fatal("transport error changed binding")
	}
	for mode, want := range map[string]error{"denied": coreHTTPError(401), "restricted": coreHTTPError(403), "unavailable": coreHTTPError(503), "wrong-device": errTrust, "wrong-grant": errTrust} {
		got := runHub("", "relocate", original.URL, endpoint(mode).URL, "--confirm")
		if !errors.Is(got, want) || got.Error() != want.Error() || snapshot(path) != saved {
			t.Fatalf("unexpected address change or diagnosis for %s: %v", mode, got)
		}
	}
	for _, mode := range []string{"fake", "replay", "redirect"} {
		start := credentials.Load()
		runHub("", "relocate", original.URL, endpoint(mode).URL, "--confirm")
		if credentials.Load() != start {
			t.Fatal("unverified credential forwarding")
		}
		if snapshot(path) != saved {
			t.Fatal("refusal changed binding")
		}
	}
	runHub("verified_preview", "relocate", original.URL, next.URL)
	if snapshot(path) != saved {
		t.Fatal("preview wrote the profile")
	}
	unlock, err := relocationLock(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	runHub("", "relocate", original.URL, next.URL, "--confirm")
	unlock()
	if snapshot(path) != saved {
		t.Fatal("lock conflict changed profile")
	}
	memory := productJoin(dir, "products", "memory", pin.Project.String()+".dpapi")
	vault := productJoin(dir, "products", "vault", pin.Device.String()+".dpapi")
	unrelatedSlot := filepath.Join(dir, "other", "products", "vault", pin.Device.String()+".dpapi")
	product := p
	product.Native = pin.Device.String()
	product.Token = "denied"
	if save(memory, product) != nil {
		t.Fatal("setup memory")
	}
	product.Token = uuid.NewString()
	product.Project = uuid.Nil
	if save(vault, product) != nil || os.MkdirAll(filepath.Dir(unrelatedSlot), 0700) != nil || save(unrelatedSlot, product) != nil {
		t.Fatal("setup vault")
	}
	a, b := snapshot(memory), snapshot(vault)
	runHub("deck_inventory", "products", original.URL, next.URL)
	runHub("unauthorized", "products", original.URL, next.URL)
	if snapshot(memory) != a || snapshot(vault) != b || snapshot(path) != saved {
		t.Fatal("preview mutated profiles")
	}
	runHub("applied", "relocate", original.URL, next.URL, "--confirm")
	moved := snapshot(path)
	runHub("unchanged", "relocate", original.URL, next.URL, "--confirm")
	runHub(next.URL, "location")
	runHub(pin.Workspace.String(), "location")
	runHub(pin.Workspace.String(), "products", original.URL, next.URL)
	runHub("\"previous_origin\":\""+original.URL+"\"", "location")
	if moved == saved || moved != snapshot(path) || strings.Contains(moved, p.Token) || snapshot(other) != untouched {
		t.Fatal("unexpected persisted change")
	}
	runHub("", "products", "https://unrelated.invalid", next.URL, "--confirm")
	runHub("unauthorized", "products", original.URL, next.URL, "--confirm")
	unrelatedBefore := snapshot(unrelatedSlot)
	same := func() {
		if snapshot(unrelatedSlot) != unrelatedBefore {
			t.Fatal("unrelated binding changed")
		}
	}
	same()
	if snapshot(memory) != a || snapshot(vault) == b {
		t.Fatal("partial failure")
	}
	b = snapshot(vault)
	retry, _ := load(memory)
	retry.Token = "authorized"
	if save(memory, retry) != nil {
		t.Fatal("memory setup")
	}
	release, e := relocationLock(filepath.Dir(memory), filepath.Base(memory))
	if e != nil {
		t.Fatal(e)
	}
	runHub("busy", "products", original.URL, next.URL, "memory", "--confirm")
	release()
	runHub("applied", "products", original.URL, next.URL, "memory", "--confirm")
	after, _ := load(memory)
	if after.Origin != next.URL || after.Token != retry.Token || snapshot(vault) != b || snapshot(path) != moved {
		t.Fatal("retry changed other profiles")
	}
	a = snapshot(memory)
	runHub("unchanged", "products", original.URL, next.URL, "--confirm")
	same()
	if snapshot(memory) != a || snapshot(vault) != b || snapshot(other) != untouched {
		t.Fatal("not idempotent")
	}
	product.Token = "other"
	if save(unrelatedSlot, product) != nil {
		t.Fatal("setup conflict")
	}
	conflict := snapshot(unrelatedSlot)
	runHub("unchanged", "products", original.URL, next.URL, "--confirm")
	if snapshot(unrelatedSlot) != conflict || snapshot(vault) != b {
		t.Fatal("overwrote unrelated alias")
	}
}
