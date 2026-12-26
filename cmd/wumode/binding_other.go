//go:build !windows

package main

import "os"

func unsafeBindingPath(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return !os.IsNotExist(err)
	}
	return info.Mode()&os.ModeSymlink != 0
}
