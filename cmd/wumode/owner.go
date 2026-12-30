package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"reflect"
	"slices"
	"time"

	"github.com/google/uuid"
)

var ownerRequired = errors.New("owner_required: use the interactive owner console or Hub")
var unknownWrite = errors.New("outcome_unknown: read the original target before retrying")

type ownerCall func(string, any) ([]byte, error)
type ownerConfirm func(string) bool

// Each approval applies to one live preview. Never accept yes/force from stdin.
func approveOnce(preview string) bool {
	code := uuid.NewString()[:8]
	at := time.Now()
	v, err := ownerPrompt(fmt.Sprintf("%q\nType %s within 60 seconds to confirm: ", preview, code), false)
	return err == nil && v == code && time.Since(at) < time.Minute
}

func ownerCommand(args []string, in io.Reader, out io.Writer) error {
	tailnet := len(args) == 4 && args[3] == "--tailnet"
	if len(args) != 3 && !tailnet || !validOrigin(args[0]) {
		return invalid
	}
	op := args[1] + " " + args[2]
	var input []byte
	switch op {
	case "messages active", "messages unread", "messages history", "messages preferences", "maintenance status", "storage status", "decision devices":
	case "messages state", "messages configure", "storage test", "storage apply", "decision revoke":
		var err error
		input, err = dailyInput(in)
		if err != nil || len(input) > 32768 {
			return invalid
		}
	case "decision assistant", "decision automation", "decision project", "decision charter":
		return ownerRequired
	default:
		return invalid
	}
	p := profile{Origin: args[0]}
	var password string
	if tailnet {
		if !approveOnce("Open a temporary owner session on " + p.Origin + " for " + op) {
			return ownerRequired
		}
	} else {
		var err error
		password, err = ownerPrompt(fmt.Sprintf("WuMode owner login to %q for %q. Password: ", p.Origin, op), true)
		if err != nil || password == "" {
			return ownerRequired
		}
	}
	return p.withOwner(password, func(send ownerCall) error {
		result, err := ownerAction(op, input, send, func(preview string) bool { return approveOnce(p.Origin + " " + op + " " + preview) })
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	})
}

func (p profile) withOwner(password string, run func(ownerCall) error) (err error) {
	client, err := p.httpsClient()
	if err != nil {
		return err
	}
	client.Jar, err = cookiejar.New(nil)
	if err != nil {
		return err
	}
	var session struct{ Current, CSRF string }
	send := func(path string, data any) ([]byte, error) {
		method := "GET"
		var body []byte
		if data != nil {
			method = "POST"
			var e error
			body, e = json.Marshal(data)
			if e != nil {
				return nil, invalid
			}
		}
		req, e := http.NewRequest(method, p.Origin+path, bytes.NewReader(body))
		if e != nil {
			return nil, invalid
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", p.Origin)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Sec-Fetch-Dest", "empty")
		if session.CSRF != "" && data != nil {
			req.Header.Set("X-CSRF-Token", session.CSRF)
		}
		res, e := client.Do(req)
		if e != nil {
			return nil, errors.New("owner_connection_unavailable")
		}
		defer res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			if res.Header.Get("X-WuMode-Messenger") == "disabled" {
				return nil, errors.New("messenger_disabled")
			}
			return nil, coreHTTPError(res.StatusCode)
		}
		b, e := io.ReadAll(io.LimitReader(res.Body, 16<<20+1))
		if e != nil || len(b) > 16<<20 {
			return nil, invalid
		}
		return b, nil
	}
	if password != "" {
		if _, err = send("/owner/login", map[string]string{"password": password}); err != nil {
			return err
		}
	}
	raw, e := send("/owner/sessions", nil)
	if e != nil || json.Unmarshal(raw, &session) != nil || session.CSRF == "" || session.Current == "" {
		return ownerRequired
	}
	defer func() {
		if _, e := send("/owner/revoke", map[string]string{"id": session.Current}); e != nil {
			err = errors.Join(err, errors.New("owner_logout_unverified: check Hub sessions"))
		}
	}()
	return run(send)
}

const msgPath = "/app/messenger/"
const storagePath = "/owner/file-storage"
const devicesPath = "/owner/devices"

type notice struct {
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
	Project   string `json:"project,omitempty"`
	Title     string `json:"title"`
	State     string `json:"state"`
	Read      int    `json:"read"`
	Ack       int    `json:"acknowledged"`
	Dismissed int    `json:"dismissed"`
	Actions   []struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	} `json:"actions,omitempty"`
}
type storageView struct {
	Active    string `json:"active"`
	Revision  int64  `json:"revision"`
	Available bool   `json:"available"`
	Versions  int64  `json:"versions"`
	Bytes     int64  `json:"bytes"`
	Locations []struct {
		ID   string `json:"id"`
		Path string `json:"path,omitempty"`
	} `json:"locations"`
}
type devicesView struct {
	Workspace uuid.UUID `json:"workspace_id"`
	Revision  int64     `json:"revision"`
	Devices   []struct {
		ID      uuid.UUID `json:"id"`
		Manager uuid.UUID `json:"manager"`
		Label   string    `json:"label"`
		Project uuid.UUID `json:"project_id"`
	} `json:"devices"`
}

func ownerWrite(call ownerCall, path string, data any) error {
	_, err := call(path, data)
	if err != nil {
		var status coreHTTPError
		if errors.As(err, &status) && status >= 400 && status < 500 {
			return err
		}
		return errors.Join(unknownWrite, err)
	}
	return nil
}
func ownerAction(op string, input []byte, call ownerCall, confirm ownerConfirm) (any, error) {
	get := func(path string, dst any) error {
		raw, err := call(path, nil)
		if err != nil {
			return err
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, dst) != nil {
			return invalid
		}
		return nil
	}
	switch op {
	case "maintenance status":
		var m struct {
			Checked     time.Time  `json:"checked_at"`
			Revision    string     `json:"revision"`
			Files       string     `json:"files"`
			Memory      string     `json:"memory"`
			Certificate string     `json:"certificate"`
			Expires     *time.Time `json:"expires_at"`
			Backup      string     `json:"backup"`
		}
		if err := get("/owner/maintenance", &m); err != nil {
			return nil, err
		}
		if m.Checked.IsZero() {
			return nil, invalid
		}
		return map[string]any{"report": m, "stale": time.Since(m.Checked) > 5*time.Minute || time.Until(m.Checked) > time.Minute}, nil
	case "storage status", "storage test", "storage apply":
		var before storageView
		if err := get(storagePath, &before); err != nil {
			return nil, err
		}
		if op == "storage status" {
			return before, nil
		}
		var q struct {
			Target   string
			Revision *int64
		}
		if strictInput(input, &q) != nil || q.Target == "" || q.Revision == nil {
			return nil, invalid
		}
		if *q.Revision != before.Revision || before.Active == q.Target {
			return nil, coreHTTPError(409)
		}
		body := map[string]any{"action": "test", "target": q.Target, "revision": before.Revision}
		raw, err := call(storagePath, body)
		if err != nil {
			return nil, err
		}
		var test struct {
			storageView
			Proof string
		}
		if json.Unmarshal(raw, &test) != nil || test.Proof == "" || test.Revision != before.Revision || test.Active != before.Active {
			return nil, coreHTTPError(409)
		}
		if op == "storage test" {
			return map[string]any{"verified": q.Target, "revision": test.Revision, "bytes": test.Bytes, "versions": test.Versions}, nil
		}
		if !confirm(fmt.Sprintf("Migrate %d versions (%d bytes) from %s to %s at revision %d", test.Versions, test.Bytes, test.Active, q.Target, test.Revision)) {
			return nil, ownerRequired
		}
		body["action"] = "apply"
		body["proof"] = test.Proof
		if err = ownerWrite(call, storagePath, body); err != nil {
			return nil, err
		}
		var after storageView
		if get(storagePath, &after) != nil || after.Active != q.Target || after.Revision != before.Revision+1 || !after.Available {
			return nil, unknownWrite
		}
		return after, nil
	case "decision devices", "decision revoke":
		var before devicesView
		if err := get(devicesPath, &before); err != nil {
			return nil, err
		}
		if before.Workspace == uuid.Nil {
			return nil, invalid
		}
		if op == "decision devices" {
			return before, nil
		}
		var q struct {
			ID        uuid.UUID
			Revision  *int64
			Workspace uuid.UUID `json:"workspace_id"`
		}
		if strictInput(input, &q) != nil || q.ID == uuid.Nil || q.Revision == nil {
			return nil, invalid
		}
		if *q.Revision != before.Revision || q.Workspace != before.Workspace {
			return nil, coreHTTPError(409)
		}
		for _, d := range before.Devices {
			if d.ID == q.ID && d.Manager == q.ID {
				affected := map[uuid.UUID]bool{}
				for _, member := range before.Devices {
					if member.Manager == q.ID {
						affected[member.ID] = true
					}
				}
				if !confirm(fmt.Sprintf("Revoke device group %s %q in %s, revision %d, including ALL managed devices and grants. Visible devices %v.", q.ID, d.Label, q.Workspace, *q.Revision, affected)) {
					return nil, ownerRequired
				}
				var fresh devicesView
				if get(devicesPath, &fresh) != nil || !reflect.DeepEqual(before, fresh) {
					return nil, coreHTTPError(409)
				}
				if err := ownerWrite(call, "/owner/agent-access", map[string]any{"Device": q.ID, "Revision": *q.Revision, "RevokeDevice": true}); err != nil {
					return nil, err
				}
				var after devicesView
				if get(devicesPath, &after) != nil || after.Workspace != q.Workspace || after.Revision <= before.Revision {
					return nil, unknownWrite
				}
				for _, v := range after.Devices {
					if v.ID == q.ID || v.Manager == q.ID || affected[v.ID] {
						return nil, unknownWrite
					}
				}
				return map[string]any{"revoked": q.ID, "workspace_id": q.Workspace}, nil
			}
		}
		return nil, coreHTTPError(409)
	case "messages preferences", "messages configure":
		var before map[string]any
		path := msgPath + "preferences"
		if err := get(path, &before); err != nil {
			return nil, err
		}
		if op == "messages preferences" {
			return before, nil
		}
		var q struct{ Expected, Settings map[string]any }
		if strictInput(input, &q) != nil || q.Settings == nil {
			return nil, invalid
		}
		if !reflect.DeepEqual(before, q.Expected) {
			return nil, coreHTTPError(409)
		}
		preview, _ := json.Marshal(q.Settings)
		if !confirm("Replace owner notification preferences with " + string(preview)) {
			return nil, ownerRequired
		}
		var fresh map[string]any
		if get(path, &fresh) != nil || !reflect.DeepEqual(before, fresh) {
			return nil, coreHTTPError(409)
		}
		if err := ownerWrite(call, path, q.Settings); err != nil {
			return nil, err
		}
		var after map[string]any
		if get(path, &after) != nil || !reflect.DeepEqual(after, q.Settings) {
			return nil, unknownWrite
		}
		return after, nil
	case "messages active", "messages unread", "messages history", "messages state":
		path := msgPath + "active"
		if op == "messages history" {
			path = msgPath + "history"
		}
		var rows []notice
		if err := get(path, &rows); err != nil {
			return nil, err
		}
		if op == "messages unread" {
			r := rows[:0]
			for _, n := range rows {
				if n.Read == 0 {
					r = append(r, n)
				}
			}
			return r, nil
		}
		if op != "messages state" {
			return rows, nil
		}
		var q struct {
			ID       string `json:"id"`
			Project  string `json:"project"`
			Revision int64  `json:"revision"`
			Action   string `json:"action"`
			Choice   string `json:"choice,omitempty"`
		}
		if strictInput(input, &q) != nil || q.ID == "" || q.Revision < 1 || !slices.Contains([]string{"read", "unread", "acknowledged", "dismissed", "respond"}, q.Action) || (q.Choice != "") != (q.Action == "respond") {
			return nil, invalid
		}
		for _, n := range rows {
			if n.ID == q.ID && n.Revision == q.Revision && n.Project == q.Project && n.State == "active" {
				if q.Action == "respond" {
					found := false
					for _, a := range n.Actions {
						if a.ID == q.Choice {
							found = true
						}
					}
					if !found {
						return nil, ownerRequired
					}
				}
				if !confirm(fmt.Sprintf("%s %q [%s, %s, rev %d] choice %q", q.Action, n.Title, n.Project, n.ID, n.Revision, q.Choice)) {
					return nil, ownerRequired
				}
				body := map[string]any{"id": q.ID, "action": q.Action, "revision": q.Revision}
				if q.Choice != "" {
					body["choice"] = q.Choice
				}
				if err := ownerWrite(call, msgPath+"state", body); err != nil {
					return nil, err
				}
				if q.Action == "dismissed" || q.Action == "respond" {
					path = msgPath + "history"
				}
				var after []notice
				if get(path, &after) != nil {
					return nil, unknownWrite
				}
				for _, v := range after {
					if v.ID == n.ID && v.Revision == n.Revision && v.Project == n.Project {
						if q.Action == "respond" && v.State == "decided" || q.Action == "read" && v.Read == 1 || q.Action == "unread" && v.Read == 0 || q.Action == "acknowledged" && v.Ack == 1 || q.Action == "dismissed" && v.Dismissed == 1 {
							return v, nil
						}
					}
				}
				return nil, unknownWrite
			}
		}
		return nil, coreHTTPError(409)
	}
	return nil, invalid
}
