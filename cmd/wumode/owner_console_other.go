//go:build !windows

package main

func ownerPrompt(string, bool) (string, error) { return "", ownerRequired }
