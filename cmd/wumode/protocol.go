package main

import "net/http"

const versionHeader = "WuMode-Version"
const legacyVersionHeader = "Witchup-Version"
const nativeHeader = "WuMode-Native"
const legacyNativeHeader = "Witchup-Native"

// Current Hub still requires the previous header names. Send both until
// Hub accepts WuMode-Version and WuMode-Native on their own.
func setVersionHeader(h http.Header, version string) {
	h.Set(versionHeader, version)
	h.Set(legacyVersionHeader, version)
}

func setNativeHeader(h http.Header, native string) {
	h.Set(nativeHeader, native)
	h.Set(legacyNativeHeader, native)
}

func protocolVersion(h http.Header) string {
	if v := h.Get(versionHeader); v != "" {
		return v
	}
	return h.Get(legacyVersionHeader)
}
