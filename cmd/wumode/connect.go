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
	"os/signal"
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
		files[devicePath(slot)] = profile{Origin: origin, Project: id, Token: token}
		if secret := b.Memory[id]; secret != "" {
			files[filepath.Join(root, "products", "memory", id.String()+".dpapi")] = profile{Origin: origin, Project: id, Token: secret, Native: b.Device.String()}
		}
	}
	if b.Vault != "" {
		files[filepath.Join(root, "products", "vault", b.Device.String()+".dpapi")] = profile{Origin: origin, Token: b.Vault, Native: b.Device.String()}
	}
	var created []string
	for path, p := range files {
		if saved, e := load(path); e == nil && saved.Project == p.Project && saved.Native == p.Native && saved.Origin == p.Origin && saved.Token == p.Token {
			continue
		}
		src := filepath.Join(tmp, uuid.NewString())
		if save(src, p) != nil || os.MkdirAll(filepath.Dir(path), 0700) != nil || os.Link(src, path) != nil {
			for _, file := range created {
				_ = os.Remove(file)
			}
			return errors.New("profile conflict or storage unavailable; existing profiles preserved; retry the same connection")
		}
		created = append(created, path)
	}
	return nil
}

func deviceDir(dir string, id uuid.UUID) string {
	return productJoin(dir, "devices", id.String())
}

func writeDeviceDir(dir string, id uuid.UUID) string {
	return productJoin(dir, "devices", id.String())
}

func installConnected(dir, origin string, b bundle) (bool, error) {
	if _, e := os.Stat(writeDeviceDir(dir, b.Device)); e == nil {
		return true, installBundle(writeDeviceDir(dir, b.Device), origin, b)
	}
	for p, token := range b.Hub {
		slot := productJoin(dir, "projects", p.String())
		if saved, e := load(devicePath(slot)); e == nil && saved.Origin == origin && saved.Project == p && saved.Token == token {
			continue
		}
		if _, err := os.Stat(devicePath(slot)); !os.IsNotExist(err) {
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
	finish := len(args) == 2 && args[1] == "--deck-finish"
	once := finish || len(args) == 2 && args[1] == "--deck-poll"
	pending := productJoin(dir, "connections", fmt.Sprintf("%x.dpapi", sha256.Sum256([]byte(origin))))
	stop := make(chan os.Signal, 1)
	if !once {
		signal.Notify(stop, os.Interrupt)
		defer signal.Stop(stop)
	}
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
		var state struct {
			Origin, Path, Branch string
			Proof                [32]byte
		}
		err := readProtected(pending, &state)
		first := os.IsNotExist(err)
		if first {
			rand.Read(raw[:])
			state.Origin, state.Path, state.Branch, state.Proof = origin, path, branch, raw
			if saveProtected(pending, state) != nil {
				return errors.New("connection storage unavailable")
			}
		} else if err != nil || state.Origin != origin || state.Proof == [32]byte{} {
			return errors.New("connection storage unavailable")
		} else {
			raw, path, branch = state.Proof, state.Path, state.Branch
		}
		challenge := sha256.Sum256(raw[:])
		link := origin + "/owner/#connect=" + hex.EncodeToString(challenge[:])
		fmt.Fprintf(out, "Codex · %s · %x\n", origin, challenge[:6])
		fmt.Fprintln(out, "Compare the fingerprint in Hub before authorizing access to shared resources and all current and future projects. Ctrl+C cancels.")
		if first {
			if err := open(link); err != nil {
				fmt.Fprintln(out, "Open this link in your browser:", link)
			}
		} else {
			fmt.Fprintln(out, "Resuming the same request. If approval is still pending:", link)
		}
	}
	proof := hex.EncodeToString(raw[:])
	sum := sha256.Sum256(append([]byte("WuMode pairing identity:"), raw[:]...))
	native := uuid.UUID(sum[:16])
	journal := productJoin(dir, "connections", fmt.Sprintf("receipt-%x.dpapi", sha256.Sum256([]byte(origin+proof))))
	forget := func() {
		_ = os.Remove(journal)
		if !once {
			_ = os.Remove(pending)
		}
	}
	if finish {
		forget()
		return json.NewEncoder(out).Encode(map[string]bool{"finished": true})
	}
	var saved struct {
		Receipt, Device uuid.UUID
		Projects        int
		Separate        bool
	}
	if err := readProtected(journal, &saved); err != nil && !os.IsNotExist(err) {
		return errors.New("connection storage unavailable")
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	reply := func(reason string) error {
		if once {
			return json.NewEncoder(out).Encode(map[string]string{"reason": reason})
		}
		return errors.New("connection " + reason)
	}
	for {
		select {
		case <-stop:
			forget()
			return errors.New("connection cancelled")
		default:
		}
		input := map[string]any{"Native": native, "ReceiptVersion": 1}
		ack := saved.Receipt != uuid.Nil
		if ack {
			input["Acknowledge"] = saved.Receipt
		} else {
			input["Path"] = path
			input["Branch"] = branch
		}
		body, _ := json.Marshal(input)
		req, err := http.NewRequest("POST", origin+remote.Prefix+"connect", bytes.NewReader(body))
		if err != nil {
			return invalid
		}
		req.Header.Set("Authorization", "Bearer "+proof)
		req.Header.Set("Content-Type", "application/json")
		setVersionHeader(req.Header, remote.Version)
		req.Header.Set("Origin", origin)
		res, err := client.Do(req)
		var response struct {
			bundle
			Confirmed bool
		}
		code := 0
		if err == nil {
			code = res.StatusCode
			if code == 200 {
				err = json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&response)
			}
			res.Body.Close()
		}
		if err != nil || code >= 500 || code == 429 || code == 408 || code == 404 {
			if once {
				if code == 404 && !ack {
					return json.NewEncoder(out).Encode(map[string]bool{"pending": true})
				}
				return reply("retry")
			}
			select {
			case <-stop:
				forget()
				return errors.New("connection cancelled")
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if code == 410 {
			forget()
			return reply("closed")
		}
		if code != 200 {
			return reply("rejected")
		}
		if ack {
			if !response.Confirmed {
				return reply("retry")
			}
			if !once {
				forget()
			}
			return json.NewEncoder(out).Encode(map[string]any{"device_id": saved.Device, "projects": saved.Projects, "use_device_flag": saved.Separate})
		}
		b := response.bundle
		if b.Receipt == uuid.Nil || b.Device == uuid.Nil {
			return reply("rejected")
		}
		if len(b.Hub) == 0 {
			return reply("empty_workspace")
		}
		separate, e := installConnected(dir, origin, b)
		if e != nil {
			return e
		}
		saved.Receipt, saved.Device, saved.Projects, saved.Separate = b.Receipt, b.Device, len(b.Hub), separate
		if saveProtected(journal, saved) != nil {
			return errors.New("connection storage unavailable")
		}
	}
}
