package a_check

import (
	"io/fs"
	"time"
)

// directoryEntry is one Go file of a directory a commitTree asks build.Context about, as its ReadDir answers it.
type directoryEntry struct {
	name string
	size int64
}

func (entry directoryEntry) Name() string { return entry.name }

func (entry directoryEntry) Size() int64 { return entry.size }

func (entry directoryEntry) Mode() fs.FileMode { return 0o644 }

func (entry directoryEntry) ModTime() time.Time { return time.Time{} }

func (entry directoryEntry) IsDir() bool { return false }

func (entry directoryEntry) Sys() any { return nil }
