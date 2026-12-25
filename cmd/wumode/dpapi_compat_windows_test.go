//go:build windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDPAPICompatWindows(t *testing.T) {
	if compatEnv("TEST_REMOTE") != "1" {
		t.Skip("requires Docker Linux containers")
	}
	oldExe := compatEnv("TEST_CLIENT_EXE_OLD")
	newExe := compatEnv("TEST_CLIENT_EXE")
	if oldExe == "" || newExe == "" {
		t.Skip("requires old and new client executables")
	}
	if !filepath.IsAbs(oldExe) || !filepath.IsAbs(newExe) {
		t.Fatal("client executable paths must be absolute")
	}
	ctx, stop := context.WithTimeout(t.Context(), 6*time.Minute)
	defer stop()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	docker := func(args ...string) string {
		t.Helper()
		b, err := exec.CommandContext(ctx, "docker", args...).Output()
		if err != nil {
			t.Fatal("docker", args[0], err)
		}
		return strings.TrimSpace(string(b))
	}
	fixture := filepath.Join(dir, "fixture")
	hubRoot := remoteHubRoot(t)
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", fixture, "./cmd/core")
	build.Dir = hubRoot
	build.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0", "GOARCH=amd64")
	build.Stderr = os.Stderr
	must(build.Run())
	container := docker("run", "--rm", "--label", "witchup.product=hub", "--label", "witchup.purpose=remote-test", "--label", "witchup.temporary=true", "--label", "witchup.run="+uuid.NewString(), "-d", "-p", "127.0.0.1::8443", "-e", "POSTGRES_HOST_AUTH_METHOD=trust", "postgres:17-alpine", "-c", "listen_addresses=")
	defer func() { must(exec.Command("docker", "stop", "-t", "2", container).Run()) }()
	docker("cp", fixture, container+":/tmp/fixture")
	docker("exec", container, "chmod", "755", "/tmp/fixture")
	origin := "https://" + docker("port", container, "8443/tcp")
	for i := 0; i < 60; i++ {
		if exec.CommandContext(ctx, "docker", "exec", container, "sh", "-c", "test -f /var/lib/postgresql/data/postmaster.pid && test $(head -1 /var/lib/postgresql/data/postmaster.pid) = 1 && pg_isready -U postgres").Run() == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	native := uuid.NewString()
	server := exec.CommandContext(ctx, "docker", "exec", "-i", "-u", "postgres", "-e", "WUMODE_TEST_REMOTE_ORIGIN="+origin, "-e", "WITCHUP_TEST_REMOTE_ORIGIN="+origin, "-e", "TEST_NATIVE="+native, "-e", "TEST_DIR="+dir, container, "/tmp/fixture", "-test.run=^TestRemoteFixture$", "-test.timeout=5m")
	stdin, err := server.StdinPipe()
	must(err)
	defer stdin.Close()
	stdout, err := server.StdoutPipe()
	must(err)
	must(server.Start())
	reader := bufio.NewReader(stdout)
	line, err := reader.ReadBytes('\n')
	must(err)
	var data struct {
		Doc, Project, Ticket, Race uuid.UUID
		Peer                       string
		Token                      string
		Cert                       []byte
	}
	if json.Unmarshal(line, &data) != nil || data.Token == "" {
		t.Fatal("fixture setup failed")
	}
	cert := filepath.Join(dir, "test.pem")
	must(os.WriteFile(cert, data.Cert, 0600))
	run := func(exe, input string, args ...string) map[string]any {
		t.Helper()
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = append(os.Environ(), "APPDATA="+dir, "CODEX_THREAD_ID="+native)
		cmd.Stdin = strings.NewReader(input)
		b, err := cmd.CombinedOutput()
		if bytes.Contains(b, []byte(data.Token)) {
			t.Fatal("credential printed")
		}
		if err != nil {
			t.Fatalf("%s %v %s", args[0], err, b)
		}
		if args[0] == "config" {
			return nil
		}
		var res map[string]any
		must(json.Unmarshal(b, &res))
		return res
	}
	run(oldExe, "", "config", origin, data.Project.String(), cert)
	login := run(oldExe, data.Token, "login")
	project := statusProjectID(login)
	device, _ := login["device_id"].(string)
	session, _ := login["session_id"].(string)
	if project == "" || device == "" || session == "" {
		t.Fatalf("old login identity: %+v", login)
	}
	if project != data.Project.String() {
		t.Fatalf("old login project_id=%s want %s", project, data.Project)
	}
	t.Logf("dpapi project_id=%s device_id=%s session_id=%s", project, device, session)
	for _, exe := range []string{newExe, oldExe} {
		got := run(exe, "", "status")
		if statusProjectID(got) != project || got["device_id"] != device || got["session_id"] != session {
			t.Fatalf("status identity changed: login=%v/%v/%v got=%v", project, device, session, got)
		}
	}
	legacy := filepath.Join(dir, "Witchup", "codex-device.dpapi")
	current := filepath.Join(dir, "WuMode", "codex-device.dpapi")
	if _, err := os.Stat(legacy); err != nil {
		if _, err = os.Stat(current); err != nil {
			t.Fatal("old client wrote neither Witchup nor WuMode device credentials")
		}
	}
	if _, err := stdin.Write([]byte("done\n")); err != nil {
		t.Fatal(err)
	}
	must(server.Wait())
}

func statusProjectID(got map[string]any) string {
	if project, _ := got["project_id"].(string); project != "" {
		return project
	}
	switch ctx := got["context"].(type) {
	case map[string]any:
		project, _ := ctx["project_id"].(string)
		return project
	case string:
		var payload map[string]any
		if json.Unmarshal([]byte(ctx), &payload) == nil {
			project, _ := payload["project_id"].(string)
			return project
		}
	}
	return ""
}
