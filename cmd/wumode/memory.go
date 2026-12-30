package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

var memoryDenied = errors.New("Memory access denied: check the project, device and agent consent")
var memoryLag = errors.New("503: Memory index is catching up. Retry after sync, without reconnecting the device")
var memoryDown = errors.New("503: Memory service unavailable. Check the service and retry")
var memoryMissing = errors.New("404: Memory item or project not found in the accessible library")
var memoryChanged = errors.New("409: repeat memory search for a current snapshot")
var memoryInvalid = errors.New("Memory HTTP 422")

func (hub profile) memoryIdentity(p profile) error {
	if p.Project != hub.Project || p.Origin != hub.Origin || p.Token == "" || p.Native == "" || !bytes.Equal(p.Roots, hub.Roots) {
		return memoryDenied
	}
	return nil
}

func (p profile) memoryCheck(client *http.Client, device uuid.UUID) error {
	if device == uuid.Nil || device.String() != p.Native {
		return memoryDenied
	}
	check, _ := json.Marshal(map[string]string{"Device": p.Native, "Project": p.Project.String()})
	data, err := p.memoryFetch(client, remote.Prefix+"memory-check", check)
	if err != nil {
		return err
	}
	var access struct{ Scope string }
	if json.Unmarshal(data, &access) != nil || access.Scope != "memory:read" {
		return memoryDenied
	}
	return nil
}

func (hub profile) memory(p profile, device uuid.UUID, action string, in io.Reader, out io.Writer) error {
	return hub.memoryMode(p, device, action, in, out, false)
}

func (hub profile) memoryMode(p profile, device uuid.UUID, action string, in io.Reader, out io.Writer, strict bool) error {
	if hub.memoryIdentity(p) != nil {
		return memoryDenied
	}
	status, err := hub.call("status", remote.Request{})
	if err != nil {
		return err
	}
	var scope struct {
		Project  uuid.UUID `json:"project_id"`
		Read     bool      `json:"memory_read"`
		Unified  bool      `json:"unified_device"`
		Business bool      `json:"business_access"`
	}
	if json.Unmarshal(status.Context, &scope) != nil || scope.Project != p.Project || !scope.Read || !scope.Unified || status.Device.String() != p.Native || device != uuid.Nil && device != status.Device {
		return memoryDenied
	}
	client, err := p.httpsClient()
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	if err := p.memoryCheck(client, status.Device); err != nil {
		return err
	}
	if action == "status" {
		return json.NewEncoder(out).Encode(map[string]any{"project_id": p.Project, "scope": "memory:read", "device_id": status.Device, "business_access": scope.Business})
	}
	if action == "sources" {
		return p.memorySources(status, hub.call, func(path string, body []byte) ([]byte, error) {
			return p.memoryFetch(client, "/api/memory/v1/"+path, body)
		}, out)
	}
	if action == "work" {
		return hub.memoryWork(in, out)
	}
	if action == "local-charter" {
		var data bytes.Buffer
		if err := hub.memoryWork(strings.NewReader("{\"Action\":\"capabilities\"}"), &data); err != nil {
			return err
		}
		var caps struct {
			LocalGit bool
			Head     string
		}
		if json.Unmarshal(data.Bytes(), &caps) != nil || !caps.LocalGit || caps.Head == "" {
			return errors.New("local Memory source unavailable, check the configured repository")
		}
		raw, _ := json.Marshal(map[string]string{"commit": caps.Head})
		in = bytes.NewReader(raw)
		action = "charter"
	}
	if action == "charter" {
		return p.readCharterMode(in, out, func(path string, body []byte) ([]byte, error) {
			return p.memoryFetch(client, "/api/memory/v1/"+path, body)
		}, strict)
	}
	path, body, err := p.memoryRequest(action, in)
	if err != nil {
		return err
	}
	data, err := p.memoryFetch(client, "/api/memory/v1/"+path, body)
	if err != nil {
		return err
	}
	_, err = out.Write(append(data, '\n'))
	return err
}

func (p profile) memoryRequest(action string, in io.Reader) (string, []byte, error) {
	id := p.Project.String()
	if action == "spaces" {
		return "projects/" + id + "/spaces", nil, nil
	}
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	var fields map[string]json.RawMessage
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &fields) != nil || fields == nil || fields["project_id"] != nil {
		return "", nil, invalid
	}
	switch action {
	case "graph", "search", "context", "ideas", "artifacts":
		fields["project_id"], _ = json.Marshal(id)
		body, err := json.Marshal(fields)
		return action, body, err
	case "document", "chunk":
		var key, snap string
		if json.Unmarshal(fields[action+"_id"], &key) != nil || key == "" || key == "." || key == ".." || strings.ContainsAny(key, "\\\x00") || (action == "chunk" && strings.Contains(key, "/")) || json.Unmarshal(fields["snapshot"], &snap) != nil || snap == "" {
			return "", nil, invalid
		}
		q := url.Values{"project_id": {id}, "snapshot": {snap}}
		delete(fields, action+"_id")
		delete(fields, "snapshot")
		if b, ok := fields["include_shared"]; ok {
			if string(b) != "true" && string(b) != "false" {
				return "", nil, invalid
			}
			q.Set("include_shared", string(b))
			delete(fields, "include_shared")
		}
		if len(fields) > 0 {
			return "", nil, invalid
		}
		return action + "s/" + url.PathEscape(key) + "?" + q.Encode(), nil, nil
	}
	return "", nil, invalid
}

func (p profile) memoryFetch(client *http.Client, path string, body []byte) ([]byte, error) {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	r, err := http.NewRequest(method, p.Origin+path, bytes.NewReader(body))
	if err != nil {
		return nil, invalid
	}
	r.Header.Set("Authorization", "Bearer "+p.Token)
	r.Header.Set("Origin", p.Origin)
	r.Header.Set("Content-Type", "application/json")
	setVersionHeader(r.Header, remote.Version)
	res, err := client.Do(r)
	if err != nil {
		return nil, errors.New("Memory HTTPS connection failed")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 404:
		return nil, memoryMissing
	case 422:
		return nil, memoryInvalid
	case 401, 403:
		return nil, memoryDenied
	case 409:
		if strings.HasSuffix(path, "/context") {
			return nil, errors.New("409: resolve published instruction conflict")
		}
		return nil, memoryChanged
	case 503:
		if res.Header.Get("WuMode-Memory-State") == "index_lag" {
			return nil, memoryLag
		}
		return nil, memoryDown
	case 200:
	default:
		return nil, fmt.Errorf("Memory HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, remote.ResponseLimit+1))
	if err != nil || len(data) > remote.ResponseLimit || !json.Valid(data) || bytes.Contains(data, []byte(p.Token)) {
		return nil, invalid
	}
	return data, nil
}
