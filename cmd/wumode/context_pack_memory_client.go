package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Cli/internal/remote"
)

type memoryOpener func(readerIdentity) (*memoryReadClient, error)
type memoryReadClient struct {
	check func() error
	read  func(string, map[string]any) ([]byte, error)
	close func()
}

func (hub profile) openPackMemory(dir string, route projectAccess, deadline time.Time) memoryOpener {
	return func(who readerIdentity) (*memoryReadClient, error) {
		if !who.Memory || who.Project != hub.Project {
			return nil, memoryDenied
		}
		base := dir
		if route.Explicit {
			base = deviceDir(dir, who.Device)
		}
		product, err := load(existingJoin(base, "products", "memory", who.Project.String()+".dpapi"))
		if err != nil || hub.memoryIdentity(product) != nil || product.Native != who.Device.String() {
			return nil, memoryDenied
		}
		client, err := product.httpsClient()
		if err != nil {
			return nil, err
		}
		ready := func() bool { client.Timeout = min(2*time.Second, time.Until(deadline)); return client.Timeout > 0 }
		return &memoryReadClient{
			close: client.CloseIdleConnections,
			check: func() error {
				if !ready() {
					return errOffline
				}
				return product.memoryCheck(client, who.Device)
			},
			read: func(action string, params map[string]any) ([]byte, error) {
				if !ready() {
					return nil, errOffline
				}
				switch action {
				case "spaces", "search", "chunk", "document":
				default:
					return nil, memoryDenied
				}
				raw, err := json.Marshal(params)
				if err != nil {
					return nil, invalid
				}
				path, body, err := product.memoryRequest(action, bytes.NewReader(raw))
				if err != nil {
					return nil, err
				}
				return product.memoryFetch(client, "/api/memory/v1/"+path, body)
			},
		}, nil
	}
}

var validMemoryHead = regexp.MustCompile(`^[0-9a-f]{40}$`)
var validChunk = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Only a preconfigured authoritative bare repository is accepted for the
// pre-cutover path. Never inspect a checkout, run Git, or follow a URL.
func trustedMain(project uuid.UUID) (string, error) {
	dir := os.Getenv("WUMODE_MEMORY_BARE_" + strings.ReplaceAll(project.String(), "-", ""))
	if !filepath.IsAbs(dir) || strings.HasPrefix(dir, `\\`) {
		return "", errOffline
	}
	if _, err := os.Stat(filepath.Join(dir, "objects")); err != nil {
		return "", errOffline
	}
	ref := filepath.Join(dir, "refs", "heads", "main")
	if info, err := os.Lstat(ref); err == nil {
		if !info.Mode().IsRegular() || info.Size() > 64 {
			return "", errOffline
		}
		raw, err := os.ReadFile(ref)
		if err == nil && validMemoryHead.MatchString(strings.TrimSpace(string(raw))) {
			return strings.TrimSpace(string(raw)), nil
		}
		return "", errOffline
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", errOffline
	}
	f, err := os.Open(filepath.Join(dir, "packed-refs"))
	if err != nil {
		return "", errOffline
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		sha, ref, _ := strings.Cut(scanner.Text(), " ")
		if ref == "refs/heads/main" && validMemoryHead.MatchString(sha) {
			return sha, nil
		}
	}
	return "", errOffline
}

type branchHead struct {
	LocalGit bool
	Head     string
}

func (r packReader) activeHead() (branchHead, error) {
	var head branchHead
	res, err := r.readRelated(remote.Request{Kind: "memory_read", Task: json.RawMessage(`{"Action":"capabilities"}`)})
	if err != nil {
		return head, err
	}
	var raw struct {
		LocalGit *bool
		Head     string
	}
	if json.Unmarshal(res.Context, &raw) != nil || raw.LocalGit == nil {
		return head, errOffline
	}
	head.LocalGit = *raw.LocalGit
	if head.LocalGit {
		head.Head = raw.Head
	} else {
		head.Head, err = trustedMain(r.identity.Project)
	}
	if err != nil || !validMemoryHead.MatchString(head.Head) {
		return branchHead{}, errOffline
	}
	return head, nil
}
