//go:build !windows

package main

func relocationLock(string, string) (func(), error) { return nil, invalid }
