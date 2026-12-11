package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// The products each mode holds, by key, with each one's content: a fresh product from the manifest main's gate
// published, a cached one from its directory in that mode's cache.
type product struct {
	name  string
	files []productFile
	// shape is the directory's full listing (directories, symlinks, files and their executable bit), which a manifest
	// can't carry.
	shape string
	// content reads one file's bytes, for offsets when two modes differ.
	content func(path string) ([]byte, error)
}

func (product product) digest() string {
	hash := sha256.New()
	for _, file := range product.files {
		fmt.Fprintf(hash, "%s %s %o\n", file.path, file.sha256, file.mode)
	}
	return hex.EncodeToString(hash.Sum(nil))
}
