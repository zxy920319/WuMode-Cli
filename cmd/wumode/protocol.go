package main

import "net/http"

const versionHeader = "WuMode-Version"
const nativeHeader = "WuMode-Native"

func setVersionHeader(h http.Header, version string) { h.Set(versionHeader, version) }
func setNativeHeader(h http.Header, native string)   { h.Set(nativeHeader, native) }
func protocolVersion(h http.Header) string           { return h.Get(versionHeader) }
