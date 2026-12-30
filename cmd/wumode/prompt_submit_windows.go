package main

import "github.com/zxy920319/WuMode-Cli/internal/submission/desktophost"

func init() { nativeSubmit = desktophost.Run }
