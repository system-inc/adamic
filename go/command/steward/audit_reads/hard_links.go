package audit_reads

import (
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// hardLinks are the second names a run's hard links gave files, each to the first name the run linked it by. A write by
// a second name writes the file itself, so it is a write of the first. A name is let go when the run unlinks it or
// renames another file over it, and it moves with a rename, its own or that of a folder above it.
type hardLinks map[string]string

// nameCalls are the calls that change which names there are and never what a file holds.
var nameCalls = map[string]bool{
	"link": true, "linkat": true, "symlink": true, "symlinkat": true, "unlink": true, "unlinkat": true, "rename": true,
	"renameat": true, "renameat2": true, "mkdir": true, "mkdirat": true, "rmdir": true, "mknod": true, "mknodat": true,
}

// writtenThrough is the first name of the file call writes by a second one, at, or "" when it writes none so.
func (links hardLinks) writtenThrough(call build_cache.TraceCall, at string) string {
	if nameCalls[call.Name] || !slices.Contains(accessesOf(call), build_cache.TraceWrite) {
		return ""
	}
	return links[at]
}

// follow takes a call that succeeded and changes names: its first path name, and written, the second it writes.
func (links hardLinks) follow(call build_cache.TraceCall, name, written string) {
	switch call.Name {
	case "link", "linkat":
		first, linked := links[name]
		if !linked {
			first = name
		}
		links[written] = first
	case "unlink", "unlinkat":
		delete(links, name)
	case "rename", "renameat", "renameat2":
		delete(links, written)
		moved := map[string]string{}
		for second, first := range links {
			if second == name || strings.HasPrefix(second, name+"/") {
				moved[written+strings.TrimPrefix(second, name)] = first
				delete(links, second)
			}
		}
		for second, first := range moved {
			links[second] = first
		}
	}
}
