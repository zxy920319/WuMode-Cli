package desktophost

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

func image(pid uint32) (string, int64) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", 0
	}
	defer windows.CloseHandle(h)
	var b [32768]uint16
	n := uint32(len(b))
	var start, end, k, u windows.Filetime
	if windows.QueryFullProcessImageName(h, 0, &b[0], &n) != nil || windows.GetProcessTimes(h, &start, &end, &k, &u) != nil {
		return "", 0
	}
	return windows.UTF16ToString(b[:n]), start.Nanoseconds()
}

func sameImage(pid uint32) bool {
	path, _ := image(pid)
	exe, err := os.Executable()
	return err == nil && path != "" && strings.EqualFold(exe, path)
}

// Diagnostic correlation only. Shell ancestry and foreground ownership are
// neither authenticated user intent nor evidence of which tab is visible.
func ancestry() (bool, bool) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, false
	}
	defer windows.CloseHandle(snap)
	parents := map[uint32]uint32{}
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for e := windows.Process32First(snap, &p); e == nil; e = windows.Process32Next(snap, &p) {
		parents[p.ProcessID] = p.ParentProcessID
	}
	var fg uint32
	_, _ = windows.GetWindowThreadProcessId(windows.GetForegroundWindow(), &fg)
	pid := uint32(os.Getpid())
	_, born := image(pid)
	var app string
	chain := false
	for range 8 {
		pid = parents[pid]
		path, t := image(pid)
		if path == "" || t > born {
			return false, false
		}
		born = t
		path = strings.ToLower(path)
		if app == "" {
			switch filepath.Base(path) {
			case "cmd.exe", "powershell.exe", "pwsh.exe", "bash.exe", "sh.exe":
				continue
			case "codex.exe":
				const suffix = `\app\resources\codex.exe`
				if !strings.HasSuffix(path, suffix) {
					return false, false
				}
				root := strings.TrimSuffix(path, suffix)
				if !strings.HasPrefix(filepath.Base(root), "openai.codex_") || !strings.HasSuffix(root, "__2p2nqsd0c76g0") || filepath.Base(filepath.Dir(root)) != "windowsapps" {
					return false, false
				}
				app = filepath.Join(root, "app", "chatgpt.exe")
				continue
			default:
				return false, false
			}
		}
		if path != app {
			break
		}
		chain = true
		if pid == fg {
			return true, true
		}
	}
	return chain, false
}
