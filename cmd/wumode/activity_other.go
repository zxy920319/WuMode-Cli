//go:build !windows

package main

import "io"

func activityCommand(profile, string, []string, io.Reader, io.Writer) error {
	return invalid // The encrypted device profile and local journal require Windows.
}
