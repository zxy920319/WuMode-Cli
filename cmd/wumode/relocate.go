package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type hubAnchor struct {
	Key       []byte    `json:"instance_key"`
	Workspace uuid.UUID `json:"workspace_id"`
	Project   uuid.UUID `json:"project_id"`
	Grant     uuid.UUID `json:"grant_id"`
	Device    uuid.UUID `json:"device_id"`
}

var (
	errTrust   = errors.New("cannot establish continuity; check the original Hub identity, project and device before changing the address")
	errChanged = errors.New("binding changed; run hub location and preview again")
	errProbe   = errors.New("Hub probe failed; check the HTTPS address, certificate, network and Hub version, then retry")
)

func currentAnchor(p profile, device uuid.UUID, client *http.Client) (hubAnchor, error) {
	var a hubAnchor
	r, err := p.callWithClient(client, "status", remote.Request{})
	if err != nil {
		return a, err
	}
	return checkedAnchor(p, device, r)
}
func checkedAnchor(p profile, device uuid.UUID, r remote.Response) (hubAnchor, error) {
	var a hubAnchor
	var live struct {
		Expires time.Time `json:"expires_at"`
	}
	if json.Unmarshal(r.Context, &a) != nil || json.Unmarshal(r.Context, &live) != nil || !live.Expires.After(time.Now()) ||
		a.Project != p.Project || a.Workspace == uuid.Nil || a.Grant == uuid.Nil || len(a.Key) != ed25519.PublicKeySize ||
		device != uuid.Nil && device != r.Device {
		return hubAnchor{}, errTrust
	}
	a.Device = r.Device
	if p.Anchor != nil && !reflect.DeepEqual(*p.Anchor, a) {
		return hubAnchor{}, errTrust
	}
	return a, nil
}

// Probe with no credentials. Keep normal chain and hostname checks, then
// bind the authenticated status call to the certificate we actually saw.
func verifyCandidate(p profile) (*http.Client, error) {
	if p.Anchor == nil || len(p.Anchor.Key) != ed25519.PublicKeySize {
		return nil, errTrust
	}
	c, err := p.httpsClient()
	if err != nil {
		return nil, errProbe
	}
	var nonce [32]byte
	rand.Read(nonce[:])
	body, _ := json.Marshal(map[string]any{"challenge": nonce[:]})
	req, err := http.NewRequest("POST", p.Origin+remote.Prefix+"origin-proof", bytes.NewReader(body))
	if err != nil {
		return nil, errProbe
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", p.Origin)
	setVersionHeader(req.Header, remote.Version)
	res, err := c.Do(req)
	if err != nil {
		return nil, errProbe
	}
	defer res.Body.Close()
	if res.StatusCode == 503 {
		return nil, errTrust
	}
	if res.StatusCode != 200 || res.TLS == nil || len(res.TLS.PeerCertificates) == 0 || protocolVersion(res.Header) != remote.Version {
		return nil, errProbe
	}
	var proof struct{ Signature []byte }
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &proof) != nil || !ed25519.Verify(p.Anchor.Key, append([]byte("wumode/origin/v1\x00"+p.Origin+"\x00"), nonce[:]...), proof.Signature) {
		return nil, errTrust
	}
	leaf := res.TLS.PeerCertificates[0]
	bound, err := p.httpsClient()
	if err != nil {
		return nil, errProbe
	}
	bound.Transport.(*http.Transport).TLSClientConfig.VerifyConnection = func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) == 0 || !s.PeerCertificates[0].Equal(leaf) {
			return errTrust
		}
		return nil
	}
	return bound, nil
}

func hubCommand(dir, native string, device, project uuid.UUID, args []string, out io.Writer) error {
	if len(args) == 0 {
		return invalid
	}
	path := selectedProfilePath(dir, native)
	p, err := threadProfile(dir, native)
	if err != nil || p.Token == "" || p.Project != project || !validOrigin(p.Origin) || unsafeBindingPath(path) {
		return invalid
	}
	if p.Anchor != nil && (device != uuid.Nil && device != p.Anchor.Device || p.Anchor.Project != project) {
		return errTrust
	}
	before, err := load(path)
	if err != nil || before.Token != p.Token || before.Origin != p.Origin || before.Project != p.Project || !reflect.DeepEqual(p.Anchor, before.Anchor) {
		return errChanged
	}
	result := map[string]any{"project_id": project, "origin": p.Origin, "remembered": p.Anchor != nil, "scope": "selected_cli_profile"}
	if p.Anchor != nil {
		result["device_id"] = p.Anchor.Device
		result["workspace_id"] = p.Anchor.Workspace
	}
	pending := 0
	for _, item := range loadQueue(dir) {
		if item.Project == p.Project && item.Status != queueSynced {
			pending++
		}
	}
	result["pending_writes"] = pending
	result["discovery"] = p.Discovery
	if pending > 0 {
		result["next"] = "reconcile context and history before sync with original request IDs"
	}
	finish := func(state string) error { result["state"] = state; return json.NewEncoder(out).Encode(result) }
	switch args[0] {
	case "discover":
		return p.discover(device, args[1:], out)
	case "discovery":
		if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
			return invalid
		}
		if args[1] == "on" && p.Anchor == nil {
			return errTrust
		}
		p.Discovery = args[1] == "on"
		result["discovery"] = p.Discovery
		if before.Discovery == p.Discovery {
			return finish("unchanged")
		}
	case "location":
		if len(args) != 1 {
			return invalid
		}
		if p.Anchor != nil && p.PreviousOrigin != p.Origin && validOrigin(p.PreviousOrigin) {
			result["previous_origin"] = p.PreviousOrigin
		}
		return finish("local")
	case "remember":
		if len(args) != 2 || args[1] != p.Origin {
			return errChanged
		}
		client, e := p.httpsClient()
		if e != nil {
			return e
		}
		anchor, e := currentAnchor(p, device, client)
		if e != nil {
			return e
		}
		result["device_id"] = anchor.Device
		result["workspace_id"] = anchor.Workspace
		if p.Anchor != nil {
			return finish("remembered")
		}
		p.Anchor = &anchor
	case "relocate":
		if (len(args) != 3 && (len(args) != 4 || args[3] != "--confirm")) || !validOrigin(args[1]) || !validOrigin(args[2]) || args[1] == args[2] {
			return invalid
		}
		if p.Origin != args[1] && p.Origin != args[2] {
			return errChanged
		}
		result["target"] = args[2]
		p.PreviousOrigin = p.Origin
		p.Origin = args[2]
		client, e := verifyCandidate(p)
		if e != nil {
			return e
		}
		if _, e = currentAnchor(p, device, client); e != nil {
			return e
		}
		if before.Origin == p.Origin {
			return finish("unchanged")
		}
		if len(args) == 3 {
			return finish("verified_preview")
		}
	default:
		return invalid
	}
	unlock, err := relocationLock(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return errChanged
	}
	defer unlock()
	if path != selectedProfilePath(dir, native) || unsafeBindingPath(path) {
		return errChanged
	}
	current, e := load(path)
	if e != nil || !reflect.DeepEqual(current, before) {
		return errChanged
	}
	p.Native = before.Native
	if err = save(path, p); err != nil {
		return errors.New("profile update failed; check hub location before retrying")
	}
	after, e := load(path)
	if e != nil || !reflect.DeepEqual(after, p) {
		return errors.New("result unknown; inspect hub location before retrying")
	}
	result["origin"] = p.Origin
	result["remembered"] = p.Anchor != nil
	if args[0] == "discovery" {
		return finish("updated")
	}
	if args[0] == "remember" {
		return finish("remembered")
	}
	return finish("applied")
}
