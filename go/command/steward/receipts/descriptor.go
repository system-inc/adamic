package receipts

import "strings"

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
