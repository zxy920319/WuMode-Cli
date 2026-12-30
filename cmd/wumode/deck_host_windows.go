package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

// The registry is discovery only. Require an authenticated release digest
// for this host and Windows signature validation, including for enrollment.
// Hold both the directory and image against replacement until exit.
func verifiedDeck(dir string, enroll bool) (string, func(), error) {
	var host string
	inv := deckRegistration(func(path string) string { host = path; return "" })
	denied := errors.New("deck_unverified: check MSI, signature and release digest")
	if inv.Installation != "registered" || dir == "" {
		return "", nil, denied
	}
	root, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	versioned := msiVersion.MatchString(inv.Version) && strings.EqualFold(host, filepath.Join(root, "Programs", "WuMode "+inv.Version, "WuMode.exe"))
	if err != nil || (!versioned && !strings.EqualFold(host, filepath.Join(root, "WuMode Preview", "WuMode.exe"))) {
		return "", nil, denied
	}
	var held []*os.File
	release := func() {
		for _, f := range held {
			f.Close()
		}
	}
	ok := false
	defer func() {
		if !ok {
			release()
		}
	}()
	paths := []string{filepath.Dir(host), host}
	if versioned {
		paths = append([]string{filepath.Join(root, "Programs")}, paths...)
	}
	for _, p := range paths {
		name, e := windows.UTF16PtrFromString(p)
		if e != nil {
			return "", nil, denied
		}
		flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
		share := uint32(windows.FILE_SHARE_READ)
		if p != host {
			flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
			share |= windows.FILE_SHARE_WRITE
		}
		h, e := windows.CreateFile(name, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, flags, 0)
		if e != nil {
			return "", nil, denied
		}
		held = append(held, os.NewFile(uintptr(h), p))
		var info windows.ByHandleFileInformation
		if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return "", nil, denied
		}
	}
	file := held[len(held)-1]
	path, _ := windows.UTF16PtrFromString(host)
	info := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: path, File: windows.Handle(file.Fd())}
	trust := windows.WinTrustData{Size: uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE, UnionChoice: windows.WTD_CHOICE_FILE, StateAction: windows.WTD_STATEACTION_VERIFY, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&info)}
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &trust)
	trust.StateAction = windows.WTD_STATEACTION_CLOSE
	closed := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &trust)
	if err != nil || closed != nil {
		return "", nil, denied
	}
	hash := sha256.New()
	if _, err = file.Seek(0, 0); err != nil {
		return "", nil, denied
	}
	if _, err = io.Copy(hash, file); err != nil {
		return "", nil, denied
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	slot := writeJoin(dir, "deck", digest+".dpapi")
	identity := "WuMode Deck v1\n" + host + "\n" + digest
	if enroll {
		supplied, e := ownerPrompt("Enter the independent SHA-256 for WuMode Deck "+inv.Version+" from your trusted release: ", false)
		if e != nil || !strings.EqualFold(supplied, digest) {
			return "", nil, denied
		}
		raw, e := protect([]byte(identity), false)
		if e != nil || os.MkdirAll(filepath.Dir(slot), 0700) != nil {
			return "", nil, denied
		}
		f, e := os.OpenFile(slot, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e == nil {
			_, e = f.Write(raw)
			if f.Close() != nil || e != nil {
				return "", nil, denied
			}
		} else if !os.IsExist(e) {
			return "", nil, denied
		}
	}
	raw, err := os.ReadFile(slot)
	if err != nil {
		return "", nil, errors.New("deck_untrusted: run wumode deck trust with the verified release SHA-256")
	}
	b, e := protect(raw, true)
	if e != nil || string(b) != identity {
		return "", nil, denied
	}
	ok = true
	return host, release, nil
}

// Share Deck's ClientOperations receipt format. Handles never leave the
// protected store except over the private input pipe to the pinned host.
func deckReceipt(host string, id uuid.UUID, raw []byte) ([]byte, error) {
	home, e := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if e != nil {
		return nil, deckUnavailable
	}
	dir := existingJoin(home, "ClientOperations")
	for _, p := range []string{filepath.Dir(dir), dir} {
		if raw != nil {
			if err := os.Mkdir(p, 0700); err != nil && !os.IsExist(err) {
				return nil, deckUnavailable
			}
		}
		z, err := windows.UTF16PtrFromString(p)
		if err != nil {
			return nil, invalid
		}
		a, err := windows.GetFileAttributes(z)
		if err != nil || a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || a&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return nil, deckUnavailable
		}
	}
	f, err := os.Open(host)
	if err != nil {
		return nil, deckUnavailable
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return nil, deckUnavailable
	}
	context := []byte("witchup-task-v1/" + id.String() + "/" + strings.ToUpper(hex.EncodeToString(hash.Sum(nil))))
	entropy := windows.DataBlob{Size: uint32(len(context)), Data: &context[0]}
	path := filepath.Join(dir, id.String()+".bin")
	save := raw != nil
	if !save {
		filename, _ := windows.UTF16PtrFromString(path)
		a, e := windows.GetFileAttributes(filename)
		if e != nil || a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return nil, deckUnavailable
		}
		slot, e := os.Open(path)
		if e != nil {
			return nil, deckUnavailable
		}
		defer slot.Close()
		raw, e = io.ReadAll(io.LimitReader(slot, 8193))
		if e != nil || len(raw) > 8192 {
			return nil, invalid
		}
	}
	if len(raw) == 0 {
		return nil, invalid
	}
	input := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	var output windows.DataBlob
	if save {
		err = windows.CryptProtectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	} else {
		err = windows.CryptUnprotectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	}
	if err != nil {
		return nil, errDenied
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	view := unsafe.Slice(output.Data, output.Size)
	defer clear(view)
	if !save {
		return append([]byte(nil), view...), nil
	}
	slot, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, errors.New("receipt_conflict: check original task status or recover the original plan")
	}
	defer slot.Close()
	if _, err = slot.Write(view); err != nil || slot.Sync() != nil {
		return nil, unknownWrite
	}
	return nil, nil
}
func deckDataRoot() (string, error) {
	home, e := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if e != nil {
		return "", e
	}
	root := filepath.Join(home, "app.wumode.desktop.preview")
	path, e := windows.UTF16PtrFromString(root)
	if e != nil {
		return "", e
	}
	attr, e := windows.GetFileAttributes(path)
	if e != nil || attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return "", deckUnavailable
	}
	return root, nil
}
