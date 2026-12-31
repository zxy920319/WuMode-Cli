package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SHA-256 of the DER signing certificate, shared with Deck's receiver gate.
// Publisher rotation is an explicit release decision, never learned from disk.
const deckPublisher = "60b07ea8756fdb0a7c787fb4e2c8fa73f84dc3de06535c38238b31342c90c6b4"

var (
	winTrust       = windows.NewLazySystemDLL("wintrust.dll")
	providerData   = winTrust.NewProc("WTHelperProvDataFromStateData")
	providerSigner = winTrust.NewProc("WTHelperGetProvSignerFromChain")
	providerCert   = winTrust.NewProc("WTHelperGetProvCertFromChain")
	neutralVersion = windows.NewLazySystemDLL("version.dll").NewProc("GetFileVersionInfoExW")
)

func officialDeck(file *os.File, version string) bool {
	path, err := windows.UTF16PtrFromString(file.Name())
	if err != nil || !msiVersion.MatchString(version) {
		return false
	}
	info := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: path, File: windows.Handle(file.Fd())}
	trust := windows.WinTrustData{
		Size: uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE,
		UnionChoice: windows.WTD_CHOICE_FILE, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&info),
		StateAction: windows.WTD_STATEACTION_VERIFY,
	}
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &trust)
	valid := err == nil && deckSigner(trust.StateData)
	trust.StateAction = windows.WTD_STATEACTION_CLOSE
	closed := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &trust)
	return valid && closed == nil && deckProduct(file.Name(), path, version)
}

// Only the primary signer of the signature just verified counts. Never
// accept a countersigner or another certificate in the embedded store.
func deckSigner(state windows.Handle) bool {
	if state == 0 || providerData.Find() != nil || providerSigner.Find() != nil || providerCert.Find() != nil {
		return false
	}
	data, _, _ := providerData.Call(uintptr(state))
	if data == 0 {
		return false
	}
	signer, _, _ := providerSigner.Call(data, 0, 0, 0)
	if signer == 0 {
		return false
	}
	leaf, _, _ := providerCert.Call(signer, 0)
	// Copy the CRYPT_PROVIDER_CERT prefix while the provider owns it.
	var cert struct {
		size    uint32
		context *windows.CertContext
	}
	if leaf == 0 || windows.ReadProcessMemory(windows.CurrentProcess(), leaf, (*byte)(unsafe.Pointer(&cert)), unsafe.Sizeof(cert), nil) != nil || uintptr(cert.size) < unsafe.Sizeof(cert) {
		return false
	}
	c := cert.context
	if c == nil || c.EncodedCert == nil || c.Length == 0 || c.Length > 1<<20 {
		return false
	}
	sum := sha256.Sum256(unsafe.Slice(c.EncodedCert, c.Length))
	return hex.EncodeToString(sum[:]) == deckPublisher
}

// Client and Worker share the signer. Check the signed host resource,
// excluding localized text supplied by an external MUI file.
func deckProduct(name string, path *uint16, version string) bool {
	size, err := windows.GetFileVersionInfoSize(name, nil)
	if err != nil || size == 0 || size > 1<<20 || neutralVersion.Find() != nil {
		return false
	}
	b := make([]byte, size)
	block := unsafe.Pointer(&b[0])
	const fileVerGetNeutral = 2
	ok, _, _ := neutralVersion.Call(fileVerGetNeutral, uintptr(unsafe.Pointer(path)), 0, uintptr(size), uintptr(block))
	if ok == 0 {
		return false
	}
	var translation *[2]uint16
	var n uint32
	if windows.VerQueryValue(block, "\\VarFileInfo\\Translation", unsafe.Pointer(&translation), &n) != nil || n != 4 || translation == nil {
		return false
	}
	prefix := fmt.Sprintf("\\StringFileInfo\\%04x%04x\\", translation[0], translation[1])
	matches := func(key, expected string) bool {
		var value *uint16
		if windows.VerQueryValue(block, prefix+key, unsafe.Pointer(&value), &n) != nil || value == nil || int(n) != len(expected)+1 {
			return false
		}
		return windows.UTF16ToString(unsafe.Slice(value, n)) == expected
	}
	return matches("ProductName", "WuMode") && matches("FileDescription", "WuMode") && matches("CompanyName", "wumode") && matches("ProductVersion", version) && matches("FileVersion", version)
}
