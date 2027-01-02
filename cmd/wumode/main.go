package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type profile struct {
	PreviousOrigin string     `json:",omitempty"`
	Discovery      bool       `json:",omitempty"`
	Anchor         *hubAnchor `json:",omitempty"`
	Origin         string
	Project        uuid.UUID
	Native         string
	Roots          []byte
	Token          string
}

var invalid = errors.New("invalid input or profile")

func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && raw == "https://"+u.Host && !strings.ContainsAny(u.Host, "%, \t")
}

var errCoreConnection = errors.New("HTTPS connection failed; retry writes with the original request_id")
var errCoreVersion = errors.New("incompatible Core version")
var errCredentialInactive = fmt.Errorf("%w: credential inactive; check expiry or revocation in Hub Access management", coreHTTPError(401))

type coreHTTPError int

func (e coreHTTPError) Error() string { return fmt.Sprintf("Core returned HTTP %d", int(e)) }

func (p profile) call(action string, in remote.Request) (remote.Response, error) {
	var out remote.Response
	if !validOrigin(p.Origin) || p.Project == uuid.Nil || p.Native == "" || p.Token == "" {
		return out, invalid
	}
	client, err := p.httpsClient()
	if err != nil {
		return out, err
	}
	if action == "files" {
		client.Timeout = 55 * time.Second
	}
	return p.callWithClient(client, action, in)
}

func (p profile) httpsClient() (*http.Client, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(p.Roots) > 0 {
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM(p.Roots) {
			return nil, invalid
		}
	}
	client := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client, nil
}
func (p profile) encodeRequest(action string, in remote.Request) ([]byte, error) {
	in.Project, in.Native = p.Project, p.Native
	b, err := json.Marshal(in)
	if err != nil {
		return nil, invalid
	}
	if limit := remote.RequestLimit(action); int64(len(b)) > limit {
		return nil, fmt.Errorf("%s request exceeds %d bytes including session metadata (excess bytes: %d)", action, limit, int64(len(b))-limit)
	}
	return b, nil
}

func (p profile) callWithClient(client *http.Client, action string, in remote.Request) (remote.Response, error) {
	var out remote.Response
	b, err := p.encodeRequest(action, in)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequest("POST", p.Origin+remote.Prefix+action, bytes.NewReader(b))
	if err != nil {
		return out, invalid
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", p.Origin)
	setVersionHeader(req.Header, remote.Version)
	res, err := client.Do(req)
	if err != nil {
		return out, errCoreConnection
	}
	defer res.Body.Close()
	if protocolVersion(res.Header) != remote.Version {
		return out, errCoreVersion
	}
	if res.StatusCode == 429 {
		if seconds, e := strconv.Atoi(res.Header.Get("Retry-After")); e == nil && seconds > 0 && seconds <= 86400 {
			return out, quotaDelay(seconds)
		}
	}
	if res.StatusCode == 401 && (action == "status" || action == "manage" && in.Kind == "capabilities") {
		var detail struct {
			Code string `json:"machine_code"`
		}
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&detail) == nil && detail.Code == "credential_inactive" {
			return out, errCredentialInactive
		}
	}
	if action == "files" && res.StatusCode == 503 {
		var problem struct{ Code string }
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&problem) == nil {
			switch problem.Code {
			case "volume_unavailable", "volume_not_writable", "volume_full", "digest_mismatch":
				return out, fmt.Errorf("FileStore: %s", problem.Code)
			}
		}
		return out, errors.New("FileStore unavailable, reconcile before retrying")
	}
	if action == "manage" && strings.HasPrefix(in.Kind, "vault_") && res.StatusCode != 200 {
		return out, vaultProblem(res.StatusCode, res.Body)
	}
	if action == "manage" && (in.Kind == "waza" || in.Kind == "combo") {
		if problem := promptProblem(res.StatusCode); problem != nil {
			return out, problem
		}
	}
	if res.StatusCode == 422 {
		var gap struct{ Delivery string }
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&gap) == nil && gap.Delivery != "" {
			return out, fmt.Errorf("delivery: %s", gap.Delivery)
		}
	}
	if res.StatusCode == 503 && action == "manage" && (in.Kind == "memory_work" || in.Kind == "memory_read") {
		if res.Header.Get("WuMode-Memory-State") == "index_lag" {
			return out, memoryLag
		}
		return out, memoryDown
	}
	if res.StatusCode == 409 && action == "manage" && in.Kind == "idea_write" {
		var conflict struct{ Version int64 }
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&conflict) == nil && conflict.Version > 0 {
			return out, fmt.Errorf("Core returned HTTP 409: current idea version %d; compare versions before retrying", conflict.Version)
		}
	}
	if res.StatusCode == 409 && action == "manage" && in.Kind == "task" {
		var preview struct {
			Preview   string
			Ancestors []struct {
				ID      uuid.UUID
				Version int64
				Title   string
			}
		}
		if json.NewDecoder(io.LimitReader(res.Body, remote.ResponseLimit)).Decode(&preview) == nil && len(preview.Ancestors) > 0 {
			raw, _ := json.Marshal(preview)
			return out, confirmationRequired{fmt.Sprintf("owner confirmation required before reopening, no task created: %s", raw)}
		}
	}
	if res.StatusCode != 200 {
		return out, coreHTTPError(res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, remote.ResponseLimit+1))
	if len(body) > remote.ResponseLimit {
		return out, fmt.Errorf("%s response exceeds %d bytes; use a narrower query and reconcile writes before retrying", action, remote.ResponseLimit)
	}
	if err != nil || json.Unmarshal(body, &out) != nil || out.Session == uuid.Nil || out.Device == uuid.Nil {
		return remote.Response{}, errors.New("invalid Core response")
	}
	return out, nil
}

func save(path string, p profile) error {
	return saveProtected(path, p)
}

func saveProtected(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return invalid
	}
	defer clear(data)
	sealed, err := protect(data, false)
	if err != nil {
		return errors.New("profile encryption unavailable")
	}
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return invalid
	}
	f, err := os.CreateTemp(dir, ".remote-*")
	if err != nil {
		return invalid
	}
	defer os.Remove(f.Name())
	_, err = f.Write(sealed)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil || os.Rename(f.Name(), path) != nil {
		return errors.New("cannot save profile")
	}
	return nil
}
func load(path string) (profile, error) {
	var p profile
	data, err := os.ReadFile(path)
	if err != nil {
		return p, invalid
	}
	plain, err := protect(data, true)
	defer clear(plain)
	if err != nil || json.Unmarshal(plain, &p) != nil {
		return profile{}, invalid
	}
	return p, nil
}
func profilePath(dir, native string) string {
	return productJoin(dir, fmt.Sprintf("remote-%x.dpapi", sha256.Sum256([]byte(native))))
}

// A shared file is only written after Core confirms the Owner explicitly
// granted device access. Keep explicit per-thread profiles authoritative.
func devicePath(dir string) string { return productJoin(dir, "codex-device.dpapi") }

func threadProfile(dir, native string) (profile, error) {
	if native == "" || dir == "" {
		return profile{}, invalid
	}
	path := selectedProfilePath(dir, native)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		p, e := load(path)
		if e != nil {
			return profile{}, invalid
		}
		if path == devicePath(dir) {
			if id, err := uuid.Parse(native); err != nil || id == uuid.Nil || id.String() != native || p.Native != "" || p.Token == "" {
				return profile{}, invalid
			}
			p.Native = native
		} else if p.Native != native {
			return profile{}, invalid
		}
		return p, nil
	}
	return profile{}, invalid
}
func selectedProfilePath(dir, native string) string {
	path := profilePath(dir, native)
	// A thread-specific grant takes precedence even when it was revoked.
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return path
	}
	return devicePath(dir)
}

// ticketLifecycle reports whether args belong to ticket start/take/note/done.
// Bare start stays a Hub JSON remote action.
func ticketLifecycle(args []string) bool {
	if len(args) == 0 {
		return false
	}
	return args[0] == "take" || args[0] == "note" || args[0] == "done" ||
		(args[0] == "start" && len(args) > 1) || (args[0] == "prepare" && len(args) > 1)
}

const compileContextHelp = `wumode [--device UUID] [--project UUID] compile-context

Read one JSON object from stdin with ticket_key or ticket_id. Example (PowerShell)
  '{"ticket_key":"OLD-17"}' | wumode --project $project compile-context

  {"purpose":"work","ticket_keys":["OLD-17","OLD-18"]}
  Read current requirements once per shared source. uses indexes shared from 1.
  For one versioned work package or delta use ticket_key with purpose=work.

  preview  Default for handoff. Check missing, conflicts and omitted. Exit 7 means partial.
  full     Seven answers with current sources. Default budget 64000 units.
  pointer  Minimal reference for the recipient to read with their own access.
  delta    Use baseline_id and context_present=true only in the same context.

With Memory available, required charter text is checked automatically.
Use include_shared=false to restrict it. Check evidence for the original
receipts. Historical and reported results do not prove current deployment.

After explicit confirmation, send the same full request and viewed_content_id
to context-baseline save. Use context-baseline forget with only baseline_id
to clear a local record. On baseline_required request a new full note.

Use "format":"json" for structured blocks. Review the goal, motivation,
decisions, rejected options and reasons, verified results, open work and
next step. Follow citations into sources. Mark unsupported answers unknown.
This read never sends ack or starts work. Keep the package private.

On source_changed, refresh context and compare versions. On budget_required,
increase budget_units. Stop on access_denied. Verify original records with
context and history.
`

func run(args []string, dir, native string, stdin io.Reader, stdout io.Writer) error {
	if len(args) >= 2 && args[0] == "--errors" && args[1] == "json" {
		return withRecovery(args[2:], dir, native, stdin, stdout)
	}
	if handled, err := offlineHelp(args, stdout); handled {
		return err
	}
	if len(args) > 0 && args[0] == "prompt-submit" {
		return promptSubmitCommand(args[1:], stdin, stdout)
	}
	if len(args) > 0 && args[0] == "deck" {
		return deckCommand(args[1:], stdin, stdout)
	}
	if len(args) > 0 && args[0] == "owner" {
		return ownerCommand(args[1:], stdin, stdout)
	}
	if len(args) == 3 && args[0] == "memory" && args[1] == "owner" && validOrigin(args[2]) {
		return (profile{Origin: args[2]}).ownerMemory(stdin, stdout)
	}
	if len(args) > 1 && args[0] == "setup" && (args[1] == "--plan" || args[1] == "--project-id" || args[1] == "--suggest" || args[1] == "--pr-template" || args[1] == "--apply") {
		return workflowHintCommand(".", args[1:], stdout)
	}
	if len(args) > 0 && args[0] == "--format" {
		return formattedRun(args[1:], dir, native, stdin, stdout)
	}
	flag, rest, err := takeSessionFlag(args)
	if err != nil {
		return err
	}
	args = rest
	if len(args) >= 2 && isPackCommand(args) && args[len(args)-2] == "compile-context" && args[len(args)-1] == "--help" {
		_, err := io.WriteString(stdout, compileContextHelp)
		return err
	}
	if len(args) > 0 && args[0] == "connect" {
		return connect(dir, args[1:], stdin, stdout)
	}
	// Observation hooks are opt-in per device/project. Codex may provide
	// session_id only on stdin. Never infer identity from the working directory.
	if len(args) >= 2 && args[len(args)-2] == "activity" && args[len(args)-1] == "codex" {
		if len(args) != 6 || args[0] != "--device" || args[2] != "--project" {
			return invalid
		}
		var payload codexActivity
		raw, e := io.ReadAll(io.LimitReader(stdin, 2<<20+1))
		if e != nil || len(raw) > 2<<20 || json.Unmarshal(raw, &payload) != nil {
			return invalid
		}
		id, ok := canonicalUUID(payload.Session)
		if !ok || id != payload.Session || flag != "" && flag != id || native != "" && native != id {
			return invalid
		}
		if env := os.Getenv("CODEX_THREAD_ID"); env != "" && env != id {
			return invalid
		}
		sanitized, _ := json.Marshal(payload)
		return boundCommand(args, dir, id, bytes.NewReader(sanitized), stdout)
	}
	if len(args) > 0 && args[0] == "hook" {
		return hookCommand(args[1:], dir, stdin, stdout)
	}
	if len(args) > 0 && args[0] == "dsh" {
		session, err := selectDSHSession(flag, os.Getenv)
		if err != nil {
			return err
		}
		id, idErr := identityFrom("dsh", "dsh", session)
		if idErr == nil {
			activeSession = id
		}
		return dshCommand(args[1:], dir, session, stdin, stdout)
	}
	if sessionlessCommand(args) {
		native = optionalSessionNative(flag, native, args[0] == "init")
		return boundCommand(args, dir, native, stdin, stdout)
	}
	if flag != "" {
		id, err := identityFrom("generic", "--session", flag)
		if err != nil {
			return err
		}
		id = sharedIdentity(id)
		native = id.Native
		activeSession = id
	} else if native == "" {
		id, _, err := resolveSession(args, os.Getenv)
		if err != nil {
			return err
		}
		if id.Native == "" {
			var found bool
			id, found, err = resolveDSHEnv(os.Getenv)
			if err != nil {
				return err
			}
			if !found {
				if a := packArgs(args); len(a) >= 2 && dailyOps[a[0]+" "+a[1]] != "" {
					if e := json.NewEncoder(stdout).Encode(recoveryFor(a[0]+" "+a[1], missingSession(), false)); e != nil {
						return e
					}
				}
				return missingSession()
			}
		} else {
			id = sharedIdentity(id)
		}
		native = id.Native
		activeSession = id
	} else if activeSession.Native != native {
		activeSession = currentIdentity(native)
	}
	return boundCommand(args, dir, native, stdin, stdout)
}

func optionalSessionNative(flag, native string, allowDSH bool) string {
	if flag != "" {
		id, err := identityFrom("generic", "--session", flag)
		if err != nil {
			return ""
		}
		dsh := strings.HasPrefix(id.Native, "dsh:")
		if dsh && !allowDSH {
			return ""
		}
		id = sharedIdentity(id)
		activeSession = id
		return id.Native
	}
	if native != "" {
		if strings.HasPrefix(native, "dsh:") && !allowDSH {
			return ""
		}
		if strings.HasPrefix(native, "dsh:") {
			label, ok := dshLabel(native)
			if !ok {
				return ""
			}
			native = mappedNative("dsh", label)
		}
		return native
	}
	id, _, err := resolveSession(nil, os.Getenv)
	if err == nil && id.Native != "" {
		dsh := strings.HasPrefix(id.Native, "dsh:")
		if dsh && !allowDSH {
			return ""
		}
		id = sharedIdentity(id)
		activeSession = id
		return id.Native
	}
	if allowDSH {
		id, found, err := resolveDSHEnv(os.Getenv)
		if err == nil && found {
			activeSession = id
			return id.Native
		}
	}
	return ""
}

func boundCommand(args []string, dir, native string, stdin io.Reader, stdout io.Writer) error {
	if a := packArgs(args); len(a) == 2 && a[0] == "project" && a[1] == "save-draft" {
		p, route, err := packProfile(args, dir, native)
		if err != nil {
			return err
		}
		return saveProjectDraft(p.Project, route, p.call, stdin, stdout)
	}
	if a := packArgs(args); len(a) > 1 && a[0] == "history" {
		return dailyCommand(args, dir, native, stdin, stdout)
	}
	if a := packArgs(args); len(a) >= 2 && dailyOps[a[0]+" "+a[1]] != "" {
		return dailyCommand(args, dir, native, stdin, stdout)
	}
	if len(args) > 0 && args[0] == "desktop" {
		return desktopCommand(args[1:], dir, stdin, stdout)
	}
	if len(args) == 1 && args[0] == "project" {
		return projectCommand(dir, native, stdout)
	}
	if len(args) > 0 && args[0] == "init" {
		return initCommand(dir, native, "", uuid.Nil, uuid.Nil, args[1:], stdout)
	}
	if len(args) > 0 && args[0] == "execution" {
		return executionCommand(dir, args[1:], stdout)
	}
	if a := packArgs(args); len(a) > 1 && a[0] == "capabilities" {
		return filterCapabilities(args, a[1:], dir, native, stdin, stdout)
	}
	if len(args) > 0 && args[0] == "capabilities" {
		if len(args) != 1 {
			return invalid
		}
		return checkoutCapabilities(dir, native, stdout)
	}
	if isPackCommand(args) {
		return contextPackCommand(args, dir, native, stdin, stdout)
	}
	if a := packArgs(args); len(a) == 2 && a[0] == "next" && a[1] == "--suggest" {
		p, route, err := packProfile(args, dir, native)
		if err != nil {
			return err
		}
		return suggestNext(p.Project, route, p.call, stdout)
	}
	if a := packArgs(args); len(a) > 0 && a[0] == "work" {
		return workCommand(args, dir, native, stdout)
	}
	if a := packArgs(args); len(a) > 0 && a[0] == "brief" {
		return briefCommand(args, dir, native, stdout)
	}
	args, _, err := applyCheckout(args, dir, native)
	if err != nil {
		return err
	}
	if len(args) == 1 && args[0] == "idea-draft" {
		return ideaDraft(stdin, stdout)
	}
	localBase := dir
	var device uuid.UUID
	if len(args) >= 3 && args[0] == "--device" {
		id, e := uuid.Parse(args[1])
		if e != nil || id == uuid.Nil || id.String() != args[1] || dir == "" || native == "" || (args[2] != "projects" && args[2] != "--project") {
			return invalid
		}
		device = id
		dir = deviceDir(dir, id)
		args = args[2:]
	}
	if len(args) > 0 && args[0] == "projects" && (len(args) == 1 || len(args) == 2 && (args[1] == "--access" || args[1] == "--access-read-only" || args[1] == "--catalog" || args[1] == "--diagnostics")) {
		return projects(dir, native, stdout, device, args[len(args)-1])
	}
	if len(args) > 1 && args[0] == "doctor" && args[1] != "--json" {
		home, _ := os.UserHomeDir()
		return operationCommand(doctorTarget{dir, home, native, checkScope{Device: device}, localBase}, args[1:], stdout)
	}
	if (len(args) == 1 || len(args) == 2 && args[1] == "--json") && args[0] == "doctor" {
		return doctorJSON(dir, native, device, uuid.Nil, stdout)
	}
	profileRoot := dir
	if len(args) >= 3 && args[0] == "--project" {
		id, e := uuid.Parse(args[1])
		if e != nil || id == uuid.Nil || args[1] != id.String() || native == "" || dir == "" {
			return invalid
		}
		args = args[2:]
		if (len(args) == 1 || len(args) == 2 && args[1] == "--json") && args[0] == "doctor" {
			return doctorJSON(dir, native, device, id, stdout)
		}
		if len(args) > 1 && args[0] == "doctor" {
			home, _ := os.UserHomeDir()
			return operationCommand(doctorTarget{dir, home, native, checkScope{id, device}, localBase}, args[1:], stdout)
		}
		if len(args) > 0 && args[0] == "init" {
			return initCommand(localBase, native, "", device, id, args[1:], stdout)
		}
		if args[0] == "config" && (len(args) < 3 || args[2] != id.String()) {
			return invalid
		}
		slot := productJoin(dir, "projects", id.String())
		if args[0] != "config" {
			// A selected project may use its own slot or the matching default,
			// never a token issued for another project.
			if _, err := os.Stat(slot); os.IsNotExist(err) {
				slot = dir
			}
			p, err := threadProfile(slot, native)
			if len(args) == 1 && args[0] == "capabilities" {
				if err != nil {
					return capabilityFailure(stdout, "unconfigured")
				}
				if p.Project != id {
					return capabilityFailure(stdout, "target_mismatch")
				}
				return queryCapabilities(p, device, stdout)
			}
			if err != nil || p.Project != id {
				return invalid
			}
		}
		if args[0] == "requirements" {
			p, e := threadProfile(slot, native)
			if e != nil || p.Project != id {
				return invalid
			}
			return p.requirements(device, args[1:], stdout)
		}
		if args[0] == "hub" {
			if len(args) > 1 && args[1] == "products" {
				return productMove(localBase, dir, slot, native, device, id, args[2:], stdout)
			}
			return hubCommand(slot, native, device, id, args[1:], stdout)
		}
		if args[0] == "sync-access" && len(args) == 1 {
			hub, err := threadProfile(slot, native)
			if err != nil || hub.Project != id {
				return invalid
			}
			return hub.syncAccess(dir, device, stdout)
		}
		if args[0] == "vault" {
			p, err := threadProfile(slot, native)
			if err != nil || p.Project != id {
				return invalid
			}
			return p.vaultCommand(localBase, dir, device, args[1:], stdin, stdout)
		}
		if args[0] == "memory" {
			if len(args) != 2 {
				return invalid
			}
			hub, err := threadProfile(slot, native)
			if err != nil || hub.Project != id {
				return invalid
			}
			product, err := load(productJoin(dir, "products", "memory", id.String()+".dpapi"))
			if err != nil {
				return memoryDenied
			}
			return hub.memory(product, device, args[1], stdin, stdout)
		}
		dir = slot
	}
	if len(args) == 1 && args[0] == "next" {
		if dir == "" || native == "" {
			return missingSession()
		}
		p, err := threadProfile(dir, native)
		if err != nil || p.Native != native {
			return invalid
		}
		return nextCommand(p, stdout)
	}
	if len(args) > 0 && (args[0] == "automation" || args[0] == "business" || args[0] == "review" || args[0] == "ticket-hook") {
		p, err := threadProfile(dir, native)
		if err != nil || dir == "" || native == "" || p.Token == "" || p.Native != native || !validOrigin(p.Origin) {
			return invalid
		}
		if args[0] == "ticket-hook" {
			return ticketHook(p, device, dir, native, args[1:], stdin, stdout)
		}
		if args[0] == "review" {
			return reviewCommand(p, device, args[1:], stdin, stdout)
		}
		if args[0] == "business" {
			return businessCommand(p, device, args[1:], stdin, stdout)
		}
		return automationCommand(p, args[1:], stdin, stdout)
	}
	if len(args) > 0 && args[0] == "activity" {
		p, err := threadProfile(dir, native)
		if err != nil || dir == "" || native == "" || p.Token == "" || !validOrigin(p.Origin) {
			return invalid
		}
		return activityCommand(p, dir, args[1:], stdin, stdout)
	}
	if len(args) > 0 && args[0] == "sync" {
		if dir == "" || native == "" {
			return missingSession()
		}
		p, err := threadProfile(dir, native)
		if err != nil || p.Native != native {
			return invalid
		}
		return syncCommand(p, dir, native, args[1:], stdout)
	}
	// Bare start keeps the Hub JSON remote action. Ticket lifecycle needs a key or --new.
	if ticketLifecycle(args) {
		if dir == "" || native == "" {
			return missingSession()
		}
		p, err := threadProfile(dir, native)
		if err != nil || p.Native != native {
			return invalid
		}
		return lifecycleCommand(p, dir, native, args, stdin, stdout)
	}
	if len(args) > 0 && (args[0] == "resume-ticket" || args[0] == "resume-link" || args[0] == "open-uri" || args[0] == "register-uri") {
		return resumeCommand(args, dir, native, stdout)
	}
	if len(args) >= 2 && args[0] == "skill" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		return skillCommand(home, args[1:], stdout)
	}
	if len(args) == 0 || dir == "" || native == "" {
		return missingSession()
	}
	path := profilePath(dir, native)
	action := args[0]
	if action == "config" {
		if len(args) != 3 && len(args) != 4 || !validOrigin(args[1]) {
			return invalid
		}
		project, err := uuid.Parse(args[2])
		if err != nil || project == uuid.Nil {
			return invalid
		}
		p := profile{Origin: args[1], Project: project, Native: native}
		if len(args) == 4 {
			p.Roots, err = os.ReadFile(args[3])
			if err != nil || len(p.Roots) == 0 || !x509.NewCertPool().AppendCertsFromPEM(p.Roots) {
				return invalid
			}
		}
		return save(path, p)
	}
	sizeOnly := len(args) == 2 && action == "complete" && args[1] == "--check-size"
	fileGet := action == "files" && len(args) > 1 && args[1] == "get"
	if len(args) != 1 && action != "setup" && !sizeOnly && !fileGet {
		return invalid
	}
	p, err := threadProfile(dir, native)
	if err != nil || p.Native != native {
		return invalid
	}
	if fileGet {
		return getTicketFile(p.Project, device, p.call, args[1:], stdout)
	}
	if action == "desktop-dispatch" || action == "desktop-status" || action == "desktop-cancel" {
		return p.desktopExchange(strings.TrimPrefix(action, "desktop-"), uuid.Nil, stdin, stdout)
	}
	if action == "setup" {
		return setupCommand(p, args, dir, stdout)
	}
	var in remote.Request
	previousToken := p.Token
	switch action {
	case "login":
		b, err := io.ReadAll(io.LimitReader(stdin, 71))
		if err != nil || len(b) > 70 {
			return invalid
		}
		p.Token = strings.TrimSpace(string(b))
		if previousToken != p.Token {
			p.Anchor = nil
			p.Discovery = false
		}
		if len(p.Token) != 68 || !strings.HasPrefix(p.Token, "wu2_") {
			return invalid
		}
		action = "status"
	case "status", "overview":
	case "files", "approve-delivery", "manage", "history", "evidence", "context", "claim", "start", "report", "complete", "block", "resume", "ack", "handoff", "retarget":
		limit := remote.RequestLimit(action)
		b, err := io.ReadAll(io.LimitReader(stdin, limit+1))
		if int64(len(b)) > limit {
			return fmt.Errorf("%s input exceeds %d bytes", action, limit)
		}
		if err != nil {
			return invalid
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Native != "" || in.Project != uuid.Nil {
			return invalid
		}
		if action == "approve-delivery" {
			if err := approvalRequest(&in); err != nil {
				return err
			}
			action = "manage"
		}
	default:
		return invalid
	}
	if sizeOnly {
		body, err := p.encodeRequest(action, in)
		if err != nil {
			return err
		}
		n := int64(len(body))
		limit := remote.RequestLimit(action)
		return json.NewEncoder(stdout).Encode(map[string]int64{"request_bytes": n, "limit_bytes": limit, "remaining_bytes": limit - n})
	}
	if action == "files" && in.Kind == "extract" {
		result, e := extractMaterial(in, p.call)
		if e != nil {
			return e
		}
		return json.NewEncoder(stdout).Encode(result)
	}
	var out remote.Response
	if args[0] == "status" && p.Discovery {
		out, err = p.readMoveNotice(device)
	} else if action == "manage" && in.Kind == "create_project" {
		out, err = p.createWithRecovery(in, device)
	} else {
		if action == "manage" && in.Kind == "message" {
			// Store only a sealed lookup key for later read-only reconciliation.
			// A local storage failure must not change existing send semantics.
			rememberMessage(dir, p, in)
		}
		out, err = p.call(action, in)
	}
	if err != nil {
		if err.Error() == "Core returned HTTP 403" {
			return fmt.Errorf("%w: access denied for %s; verify session and project grants", err, action)
		}
		if in.Ticket != uuid.Nil && action != "context" && (err.Error() == "Core returned HTTP 409" || action == "complete" && err.Error() == "Core returned HTTP 400") {
			fresh, readErr := p.call("context", remote.Request{Ticket: in.Ticket, Project: in.Project, Native: in.Native})
			if readErr != nil {
				return fmt.Errorf("%w: context refresh failed (%v); no retry submitted", err, readErr)
			}
			if fresh.Continuable != nil && fresh.State == "in_progress" && in.Kind == "" && (action == "claim" || action == "start") {
				return fmt.Errorf("%w: another session is running this ticket. If explicitly requested, read context and history, then start with kind=continue_active and execution_id from continuable_execution_id", err)
			}
			if fresh.Version != in.Version || fresh.Snapshot == nil || *fresh.Snapshot != in.Snapshot {
				return fmt.Errorf("%w: refreshed %s version %d; compare current requirements and assignment before retrying", err, fresh.State, fresh.Version)
			}
			if action == "claim" && (fresh.State == "done" || fresh.State == "in_progress" && !fresh.Assigned && fresh.Execution == nil) {
				return fmt.Errorf("%w: check history and assignment. For completed or manually started owner work, use manage kind=continue_work_preview and continue_work only with explicit owner authorization", err)
			}
			if action == "complete" {
				var req struct {
					Ticket struct {
						Definition struct {
							Goal       string
							GoalSource string `json:"goal_source"`
							Acceptance []struct {
								ID       string
								Required bool
							}
						}
					}
				}
				if json.Unmarshal(fresh.Context, &req) == nil {
					d := req.Ticket.Definition
					if d.Goal != "" || d.GoalSource != "" {
						if in.Evidence["goal.status"] != "achieved" || strings.TrimSpace(in.Evidence["goal.result"]) == "" || strings.TrimSpace(in.Evidence["goal.evidence"]) == "" || strings.TrimSpace(in.Evidence["goal.gaps"]) == "" {
							return fmt.Errorf("%w: verify the current goal before completion and supply goal.status=achieved, goal.result, goal.evidence and goal.gaps", err)
						}
					}
					for _, ac := range req.Ticket.Definition.Acceptance {
						if ac.Required && strings.TrimSpace(in.Evidence[ac.ID]) == "" {
							return fmt.Errorf("%w: missing evidence for %q; verify the result before completion", err, ac.ID)
						}
					}
				}
			}
			return fmt.Errorf("%w: refreshed version unchanged; check assignment, execution and request key", err)
		}
		return err
	}
	if args[0] == "login" {
		if out.CodexDevice {
			// Move a successful device login out of the thread-specific config.
			// Only discard the bootstrap file when it still matches this login.
			shared := p
			shared.Native = ""
			if err = save(devicePath(dir), shared); err != nil {
				return err
			}
			if current, e := load(path); e == nil && current.Token == previousToken && current.Native == native && current.Origin == p.Origin && current.Project == p.Project && bytes.Equal(current.Roots, p.Roots) {
				if err = os.Remove(path); err != nil {
					return err
				}
			}
		} else if err = save(path, p); err != nil {
			return err
		}
	}
	if args[0] == "status" && device != uuid.Nil && out.Device != device {
		return errors.New("status: target_mismatch; verify the selected device in Hub")
	}
	if args[0] == "status" || args[0] == "login" {
		rememberExecution(dir, native, p, out)
		return writeStatus(stdout, currentIdentity(native), out, "authorized")
	}
	rememberExecution(dir, native, p, out)
	if action == "manage" && in.Kind == "create_project" {
		// Creation already committed. Never report a failed pickup as a
		// failed creation, or switch the caller's checkout to the new target.
		pickup := p.createdProject(profileRoot, out, in.Object)
		return json.NewEncoder(stdout).Encode(struct {
			remote.Response
			Access projectPickup `json:"project_access"`
		}{out, pickup})
	}
	return json.NewEncoder(stdout).Encode(out)
}

func writeStatus(stdout io.Writer, id sessionIdentity, out any, authorization string) error {
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return json.NewEncoder(stdout).Encode(out)
	}
	payload["agent"] = id.Agent
	payload["session_source"] = id.Source
	payload["agent_session_id"] = id.Raw
	payload["native_id"] = id.Native
	payload["authorization"] = authorization
	return json.NewEncoder(stdout).Encode(payload)
}

func main() {
	dir, _ := os.UserConfigDir()
	os.Exit(cliExit(os.Args[1:], dir, os.Stdin, os.Stdout, os.Stderr))
}

func cliExit(args []string, dir string, in io.Reader, out, errOut io.Writer) int {
	if len(args) > 0 && args[0] == "--turn" {
		if len(args) < 2 {
			fmt.Fprintln(errOut, "usage: wumode --turn new|ID COMMAND ...")
			return 1
		}
		key := args[1]
		args = args[2:]
		turn := beginTurn(key, args)
		if len(args) == 0 || (len(args) == 2 && args[0] == "--session") {
			if turn == nil {
				return 1
			}
			if key == "new" {
				turn.report(out)
			} else {
				writeTotal(out, turn.base)
			}
			return 0
		}
		if turn != nil {
			defer turn.report(errOut)
			out = &countedOutput{dst: out, turn: turn}
			errOut = &countedOutput{dst: errOut, turn: turn}
		}
	}
	if err := run(args, dir, "", in, out); err != nil {
		var result packExit
		if errors.As(err, &result) {
			return int(result)
		}
		fmt.Fprintln(errOut, err)
		if errors.Is(err, invalid) {
			_, rest, _ := takeSessionFlag(args)
			if a := packArgs(rest); len(a) > 0 && (a[0] == "claim" || a[0] == "start" || a[0] == "work" || a[0] == "brief") {
				fmt.Fprintln(errOut, inputHint(a[0]))
			}
		}
		return 1
	}
	return 0
}

func approvalRequest(in *remote.Request) error {
	var c struct {
		CompletedMerges                                         map[string]string `json:",omitempty"`
		Commits                                                 []string          `json:",omitempty"`
		Release, Product, Version, Environment, Scope, Evidence string
		Tickets                                                 []string
		Action, Stage                                           string
	}
	dec := json.NewDecoder(bytes.NewReader(in.Task))
	dec.DisallowUnknownFields()
	if in.Key == uuid.Nil || in.Version < 1 || in.Kind != "" || dec.Decode(&c) != nil || c.Action != "" || c.Stage != "" || c.Release == "" || c.Product == "" || c.Version == "" || c.Environment == "" || c.Scope == "" || len(c.Tickets) == 0 || strings.TrimSpace(c.Evidence) == "" {
		return invalid
	}
	if c.CompletedMerges != nil || c.Commits != nil {
		valid := func(s string) bool {
			return len(s) == 40 && strings.Trim(s, "0123456789abcdef") == "" && s != strings.Repeat("0", 40)
		}
		if len(c.CompletedMerges) == 0 || len(c.Commits) != 1 || !valid(c.Commits[0]) {
			return invalid
		}
		seen := make(map[string]bool)
		for _, id := range c.Tickets {
			if seen[id] {
				return invalid
			}
			seen[id] = true
		}
		for id, sha := range c.CompletedMerges {
			if !seen[id] || !valid(sha) {
				return invalid
			}
		}
	}
	c.Action, c.Stage = "agent_approve", "approved"
	in.Kind = "delivery"
	in.Task, _ = json.Marshal(c)
	return nil
}
