package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type bundle struct {
	Receipt     uuid.UUID `json:"Receipt,omitzero"`
	Device      uuid.UUID
	Hub, Memory map[uuid.UUID]string
	Vault       string
}

// Persist only protected profiles. Never clobber an existing project slot.
func installBundle(dir, origin string, b bundle) error {
	if b.Device == uuid.Nil || len(b.Hub) == 0 || !validOrigin(origin) {
		return invalid
	}
	root := productRoot(dir)
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".connect-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	files := map[string]profile{}
	for id, token := range b.Hub {
		if id == uuid.Nil || token == "" {
			return invalid
		}
		slot := filepath.Join(root, "projects", id.String())
		files[writeDevicePath(slot)] = profile{Origin: origin, Project: id, Token: token}
		if secret := b.Memory[id]; secret != "" {
			files[filepath.Join(root, "products", "memory", id.String()+".dpapi")] = profile{Origin: origin, Project: id, Token: secret, Native: b.Device.String()}
		}
	}
	if b.Vault != "" {
		files[filepath.Join(root, "products", "vault", b.Device.String()+".dpapi")] = profile{Origin: origin, Token: b.Vault, Native: b.Device.String()}
	}
	var created []string
	for path, p := range files {
		src := filepath.Join(tmp, uuid.NewString())
		if save(src, p) != nil || os.MkdirAll(filepath.Dir(path), 0700) != nil || os.Link(src, path) != nil {
			for _, file := range created {
				_ = os.Remove(file)
			}
			return errors.New("profile conflict or storage unavailable; existing profiles preserved; revoke the new device in Hub")
		}
		created = append(created, path)
	}
	return nil
}

func deviceDir(dir string, id uuid.UUID) string {
	return existingJoin(dir, "devices", id.String())
}

func writeDeviceDir(dir string, id uuid.UUID) string {
	return writeJoin(dir, "devices", id.String())
}

func installConnected(dir, origin string, b bundle) (bool, error) {
	for p := range b.Hub {
		slot := existingJoin(dir, "projects", p.String())
		if _, err := os.Stat(slot); !os.IsNotExist(err) {
			return true, installBundle(writeDeviceDir(dir, b.Device), origin, b)
		}
	}
	return false, installBundle(dir, origin, b)
}

// Pairing has its own identity and never reads a checkout or agent session.
func connect(dir string, args []string, in io.Reader, out io.Writer) error {
	return pairDevice(dir, args, in, out, openConsent)
}
func pairDevice(dir string, args []string, in io.Reader, out io.Writer, open func(string) error) error {
	if len(args) < 1 || len(args) > 2 || dir == "" || !validOrigin(args[0]) {
		return errors.New("usage: wumode connect https://hub-host[:port] [branch]")
	}
	origin := args[0]
	var raw [32]byte
	path, branch := "wumode://unbound", "unbound"
	once := len(args) == 2 && args[1] == "--deck-poll"
	if once {
		// Only native Deck holds the verifier. Never expose it to argv or the browser.
		data, err := io.ReadAll(io.LimitReader(in, 33))
		if err != nil || len(data) != 32 {
			return invalid
		}
		copy(raw[:], data)
	} else {
		if len(args) == 2 {
			branch = args[1]
			if branch == "" || strings.ContainsAny(branch, "\\\r\n") || strings.HasPrefix(branch, "-") {
				return invalid
			}
			var err error
			path, err = os.Getwd()
			if err != nil {
				return invalid
			}
		}
		rand.Read(raw[:])
		challenge := sha256.Sum256(raw[:])
		link := origin + "/owner/#connect=" + hex.EncodeToString(challenge[:])
		fmt.Fprintf(out, "Codex · %s · %x\n", origin, challenge[:6])
		fmt.Fprintln(out, "Compare the fingerprint in Hub before authorizing access to shared resources and all current and future projects. Cancel if it differs.")
		if err := open(link); err != nil {
			fmt.Fprintln(out, "Open this link in your browser:", link)
		}
	}
	native := uuid.NewString()
	body, _ := json.Marshal(map[string]string{"Native": native, "Path": path, "Branch": branch})
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); {
		req, e := http.NewRequest("POST", origin+remote.Prefix+"connect", bytes.NewReader(body))
		if e != nil {
			return invalid
		}
		req.Header.Set("Authorization", "Bearer "+hex.EncodeToString(raw[:]))
		req.Header.Set("Content-Type", "application/json")
		setVersionHeader(req.Header, remote.Version)
		req.Header.Set("Origin", origin)
		res, e := client.Do(req)
		if e != nil {
			return errors.New("exchange interrupted; check Hub device list before reconnecting")
		}
		if res.StatusCode == 404 {
			res.Body.Close()
			if once {
				return json.NewEncoder(out).Encode(map[string]bool{"pending": true})
			}
			time.Sleep(2 * time.Second)
			continue
		}
		var b bundle
		e = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&b)
		res.Body.Close()
		if e != nil || res.StatusCode != 200 {
			return errors.New("device exchange rejected or incomplete; check Hub device list")
		}
		separate, err := installConnected(dir, origin, b)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"device_id": b.Device, "projects": len(b.Hub), "use_device_flag": separate})
	}
	return errors.New("device approval timed out; check Devices in Hub before starting a new connection")
}
