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

// Match the per-user Deck MSI contract, including its legacy registry name.
// This is diagnostic information only. Never open or launch a registered path.
func deckInventory() deckStatus { return deckRegistration(deckProcess) }
func deckRegistration(lookup func(string) string) deckStatus {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Witchup\DesktopPreview`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return deckStatus{Installation: "not_installed", Process: "untracked"}
	}
	if err != nil {
		return deckStatus{Installation: "unknown", Process: "unknown"}
	}
	defer k.Close()
	read := func(name string) string {
		s, t, err := k.GetStringValue(name)
		if err != nil || t != registry.SZ {
			return ""
		}
		return s
	}
	return registeredDeck(read("InstallLocation"), read("Manifest"), read("Worker"), lookup)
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
