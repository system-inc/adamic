package plan

import (
	"io/fs"
	"time"
)

// sourceEntry is one entry of a sourceTree directory, as build.Context's ReadDir answers it.
type sourceEntry struct {
	name      string
	size      int64
	directory bool
}

func (entry sourceEntry) Name() string { return entry.name }

func (entry sourceEntry) Size() int64 { return entry.size }

func (entry sourceEntry) Mode() fs.FileMode {
	if entry.directory {
		return fs.ModeDir | 0o755
	}
	return 0o644
}

func (entry sourceEntry) ModTime() time.Time { return time.Time{} }

func (entry sourceEntry) IsDir() bool { return entry.directory }

func (entry sourceEntry) Sys() any { return nil }
