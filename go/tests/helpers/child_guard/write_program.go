package child_guard

import (
	"os"
	"syscall"
)

// WriteProgram writes contents to path as a program this process, or one it starts, can run at once. An existing file
// is written over.
//
// A process starting a child copies every descriptor it has open into it, and the child holds them until it execs. So
// a child some other test starts while path is being written holds path open for writing for a moment after the write
// is done, longer the busier the machine, and Linux refuses to run a file that anything has open for writing: "text
// file busy", `ETXTBSY` (go.dev/issue/22315). Go starts every child holding syscall.ForkLock for writing, so holding it
// for reading from the open to the close keeps any child from being started in between. Holding it for reading is
// enough, and lets tests write their programs at the same time. Trying again on `ETXTBSY` would only hide the race.
func WriteProgram(path string, contents []byte) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, contents, 0o755)
}
