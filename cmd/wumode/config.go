package main

import "path/filepath"

const productFolder = "WuMode"

func productRoot(base string) string {
	return filepath.Join(base, productFolder)
}

func productJoin(base string, elem ...string) string {
	return filepath.Join(append([]string{productRoot(base)}, elem...)...)
}

func productRoots(base string) []string {
	return []string{productRoot(base)}
}
