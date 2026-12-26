package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
	"io"
	"net/http"
	"net/http/cookiejar"
)

func (p profile) memoryWork(in io.Reader, out io.Writer) error {
	body, err := io.ReadAll(io.LimitReader(in, 1<<20+1))
	var cmd struct{ Action string }
	if err != nil || len(body) > 1<<20 || json.Unmarshal(body, &cmd) != nil || cmd.Action == "" {
		return invalid
	}
	kind := "memory_work"
	switch cmd.Action {
	case "list", "pending", "activity", "preview", "organize", "reviews", "capabilities", "lessons", "history", "changes", "diff", "events", "receipt", "preferences", "export":
		kind = "memory_read"
	}
	r, err := p.call("manage", remote.Request{Kind: kind, Task: body})
	if err != nil {
		return err
	}
	if !json.Valid(r.Context) {
		return memoryDenied
	}
	return json.NewEncoder(out).Encode(r.Context)
}

// A projectless interactive owner uses an ephemeral browser session. Never
// save the login response, password or cookies in a project/device profile.
func (p profile) ownerMemory(in io.Reader, out io.Writer) error {
	body, err := io.ReadAll(io.LimitReader(in, 3<<20))
	var envelope struct {
		EnableProjectMemory bool
		Password            string
		Command             json.RawMessage
	}
	if err != nil || json.Unmarshal(body, &envelope) != nil || len(envelope.Command) == 0 || len(envelope.Command) > 2<<20 {
		return invalid
	}
	client, err := p.httpsClient()
	if err != nil {
		return err
	}
	client.Jar, err = cookiejar.New(nil)
	if err != nil {
		return err
	}
	send := func(route string, payload []byte, csrf string) ([]byte, error) {
		method := "POST"
		if payload == nil {
			method = "GET"
		}
		path := "/owner/" + route
		if route == "board-memory" {
			path = "/app/board/memory"
		}
		req, e := http.NewRequest(method, p.Origin+path, bytes.NewReader(payload))
		if e != nil {
			return nil, invalid
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", p.Origin)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Sec-Fetch-Dest", "empty")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		res, e := client.Do(req)
		if e != nil {
			return nil, memoryDown
		}
		defer res.Body.Close()
		if res.Header.Get("WuMode-Memory-State") == "index_lag" {
			return nil, memoryLag
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, fmt.Errorf("Memory %s HTTP %d", route, res.StatusCode)
		}
		raw, e := io.ReadAll(io.LimitReader(res.Body, 16<<20+1))
		if e != nil || len(raw) > 16<<20 {
			return nil, invalid
		}
		return raw, nil
	}
	if envelope.Password != "" {
		login, _ := json.Marshal(map[string]string{"password": envelope.Password})
		if _, err = send("login", login, ""); err != nil {
			return err
		}
	}
	raw, err := send("sessions", nil, "")
	if err != nil {
		return err
	}
	var session struct{ CSRF, Current string }
	if json.Unmarshal(raw, &session) != nil || session.CSRF == "" || session.Current == "" {
		return memoryDenied
	}
	revoke, _ := json.Marshal(map[string]string{"id": session.Current})
	defer send("revoke", revoke, session.CSRF)
	var cmd struct{ Project string }
	if json.Unmarshal(envelope.Command, &cmd) != nil {
		return invalid
	}
	if cmd.Project != "" {
		if !envelope.EnableProjectMemory {
			return memoryDenied
		}
		payload, _ := json.Marshal(map[string]string{"Action": "enable", "Project": cmd.Project})
		if _, err = send("board-memory", payload, session.CSRF); err != nil {
			return err
		}
	}
	data, err := send("personal-memory", envelope.Command, session.CSRF)
	if err != nil {
		return err
	}
	if !json.Valid(data) {
		return invalid
	}
	_, err = out.Write(append(data, '\n'))
	return err
}
