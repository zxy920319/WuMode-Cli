package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Neither MSI registration is a source of executable paths for launch.
func deckInventory() deckStatus { return deckRegistration(deckProcess) }

type deckMSI struct{ version, dir, worker string }

func readDeckMSI(key string) (deckMSI, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Witchup\`+key, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return deckMSI{}, err
	}
	defer k.Close()
	read := func(name string) string {
		s, t, err := k.GetStringValue(name)
		if err != nil || t != registry.SZ {
			return ""
		}
		return s
	}
	if key == "WuMode042" {
		return deckMSI{version: read("Version")}, nil
	}
	return deckMSI{version: read("Manifest"), dir: read("InstallLocation"), worker: read("Worker")}, nil
}

func deckRegistration(lookup func(string) string) deckStatus {
	root, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return deckStatus{Installation: "unknown", Process: "unknown"}
	}
	return resolveDeck(root, readDeckMSI, lookup)
}

var msiVersion = regexp.MustCompile(`^[0-9]{1,5}([.][0-9]{1,5}){2}$`)

func resolveDeck(root string, read func(string) (deckMSI, error), lookup func(string) string) deckStatus {
	current, ce := read("WuMode042")
	legacy, le := read("DesktopPreview")
	for _, err := range []error{ce, le} {
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			return deckStatus{Installation: "unknown", Process: "unknown"}
		}
	}
	incomplete := deckStatus{Installation: "incomplete", Process: "unknown"}
	if ce != nil && le != nil {
		return deckStatus{Installation: "not_installed", Process: "untracked"}
	}
	if ce == nil {
		if le == nil || !msiVersion.MatchString(current.version) {
			return incomplete
		}
		dir := filepath.Join(root, "Programs", "WuMode "+current.version)
		return registeredDeck(dir, current.version, current.version, lookup)
	}
	if !strings.EqualFold(strings.TrimRight(legacy.dir, `\/`), filepath.Join(root, "WuMode Preview")) {
		return incomplete
	}
	return registeredDeck(legacy.dir, legacy.version, legacy.worker, lookup)
}

func registeredDeck(dir, version, worker string, lookup func(string) string) deckStatus {
	if len(dir) < 3 || !filepath.IsAbs(dir) || len(filepath.VolumeName(dir)) != 2 ||
		strings.ContainsAny(dir[2:], ":\r\n") || version != worker || !regexp.MustCompile("^[0-9]{1,5}([.][0-9]{1,5}){2,3}$").MatchString(version) {
		return deckStatus{Installation: "incomplete", Process: "unknown"}
	}
	for _, part := range strings.FieldsFunc(dir, func(r rune) bool { return r == '\\' || r == '/' }) {
		if part == ".." || part == "." {
			return deckStatus{Installation: "incomplete", Process: "unknown"}
		}
	}
	return deckStatus{Installation: "registered", Version: version, Process: lookup(filepath.Join(dir, "WuMode.exe"))}
}

// An independent CLI has the same basename. Only the exact registered
// host in this Windows session counts. Inaccessible candidates stay unknown.
func deckProcess(host string) string {
	var session uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &session) != nil {
		return "unknown"
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return "unknown"
	}
	defer windows.CloseHandle(snap)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	result := "not_running"
	for err = windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
		if !strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), filepath.Base(host)) {
			continue
		}
		var sid uint32
		if windows.ProcessIdToSessionId(p.ProcessID, &sid) != nil {
			result = "unknown"
			continue
		}
		if sid != session {
			continue
		}
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.ProcessID)
		if e != nil {
			result = "unknown"
			continue
		}
		buf := make([]uint16, 32768)
		n := uint32(len(buf))
		e = windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
		windows.CloseHandle(h)
		if e != nil {
			result = "unknown"
			continue
		}
		if strings.EqualFold(windows.UTF16ToString(buf[:n]), host) {
			return "running"
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return "unknown"
	}
	return result
}
