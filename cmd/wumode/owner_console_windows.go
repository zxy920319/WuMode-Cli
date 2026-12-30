package main

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// CONIN$ is independent of piped JSON. Never read credentials or approvals
// from the request, command line, environment, or a saved device profile.
func ownerPrompt(label string, secret bool) (string, error) {
	f, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return "", ownerRequired
	}
	defer f.Close()
	out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return "", ownerRequired
	}
	defer out.Close()
	h := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return "", ownerRequired
	}
	if secret {
		if windows.SetConsoleMode(h, mode&^windows.ENABLE_ECHO_INPUT) != nil {
			return "", ownerRequired
		}
		defer windows.SetConsoleMode(h, mode)
	}
	if _, err = fmt.Fprint(out, label); err != nil {
		return "", ownerRequired
	}
	var buf [1024]uint16
	var n uint32
	if windows.ReadConsole(h, &buf[0], uint32(len(buf)), &n, nil) != nil || n == 0 || n >= uint32(len(buf)) {
		return "", ownerRequired
	}
	defer clear(buf[:])
	fmt.Fprintln(out)
	return strings.TrimRight(windows.UTF16ToString(buf[:n]), "\r\n"), nil
}
