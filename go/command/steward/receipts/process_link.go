package receipts

import (
	"regexp"
	"strings"
)

// processLink matches a link in /proc that leads back to a file system: a process's working folder, its root, a file
// it holds open or has mapped. Those of /dev lead there too. What is below one comes second. A process's exe isn't
// among them, since the program it leads to was asked about when it was run.
var processLink = regexp.MustCompile(`^(/proc/(?:self|thread-self|[0-9]+)(?:/task/[0-9]+)?/` +
	`(?:cwd|root|fd/[0-9]+|map_files/[^/]+)|/dev/(?:fd/[0-9]+|stdin|stdout|stderr))(/.*)?$`)

// isThroughProcess says a call that names name goes through such a link, and so to a file the name doesn't tell: to
// something below it, or to what the link itself leads to. isItself is a call that stops at a link at name's end, which
// learns only the link's text.
func isThroughProcess(name string, isItself bool) bool {
	found := processLink.FindStringSubmatch(name)
	return found != nil && (found[2] != "" || !isItself)
}

// isProcessLink says name is such a link itself, with nothing below it.
func isProcessLink(name string) bool {
	return isThroughProcess(name, false) && !isThroughProcess(name, true)
}

// noFile matches what the trace says a descriptor leads to where that is no file: a pipe, a socket, or one of the
// kernel's own with no name.
var noFile = regexp.MustCompile(`^(pipe|socket|anon_inode):`)

// A descriptor is what an open returned: its number, and the path it landed at.
type descriptor struct{ number, path string }

// isNamedBy says name is the link of a process's own that leads to held.
func (held descriptor) isNamedBy(name string) bool {
	number, isOwn := strings.CutPrefix(name, "/proc/self/fd/")
	if !isOwn {
		number, isOwn = strings.CutPrefix(name, "/dev/fd/")
	}
	return isOwn && held.path != "" && number == held.number
}
