//go:build linux || darwin

package native_runtime

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// The lock is a file of its own for the platforms whose syscall has flock; elsewhere runtime_lock_other.go's
// lockRuntime takes none. Only CachedRuntime reaches it, never an archive's build (RuntimeRequest.Build);
// runtime_products' runtimeFiles names it all the same, with every Go file of the package, so an archive's key holds
// the package whole.

// runtimeLockWait is the longest a process waits on another building the runtime archive it wants (lockRuntime). A
// build takes up to about a minute on a loaded tree builder, and a waiter waits only on the one build holding the lock,
// so a holder past this is stuck, not slow: the waiter builds as it would have without the lock, since a lock may slow
// a build but must never hang one.
const runtimeLockWait = 5 * time.Minute

// runtimeLockPoll is how often a waiter tries the lock again. Each try is one system call, and a waiter finds its
// archive within one of these of its builder's rename.
const runtimeLockPoll = 50 * time.Millisecond

// lockRuntime takes the lock beside the runtime archive's directory, directory+".lock", which a process building it
// holds from its second look to its rename, so of the processes that miss one key together one compiles it and the rest
// find what it published (Loom's tree builders, Oct 28: hundreds of product tests on one cache built one key 22 times).
// It is beside the directory, never in it, since the directory is published whole by rename, and it reaches neither the
// archive's bytes nor its key. flock's lock goes with its holder, so a build that crashed never leaves it held. It
// returns the release. A lock it can't open or take, or one another process still holds after runtimeLockWait, it says
// so to notes (the build's Options.NotesWriter, stderr unless a caller hands another), never in the build log, and
// returns a release that does nothing: the caller builds as it would have without the lock.
func lockRuntime(directory string, notes io.Writer) func() {
	key := filepath.Base(directory)
	lock, openError := os.OpenFile(directory+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if openError != nil {
		// Ignored: the runtime builds without the lock either way, and notes are the only place it says why.
		fmt.Fprintf(notes, "native: building runtime %s without its lock: %v\n", key, openError)
		return func() {
			// No lock was taken, so there is nothing to release.
		}
	}
	// A try that would block returns at once, so the wait is bounded by the deadline rather than by the holder.
	deadline := time.Now().Add(runtimeLockWait)
	for {
		flockError := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if flockError == nil {
			return func() {
				// Ignored: flock's lock goes with its open file, so the close below releases it whatever unlocking
				// said.
				syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
				// Ignored: the file holds nothing, and its descriptor is released even when close reports an error,
				// which drops the lock with it.
				lock.Close()
			}
		}
		if !errors.Is(flockError, syscall.EWOULDBLOCK) && !errors.Is(flockError, syscall.EINTR) {
			// Ignored: the file holds nothing and no lock was taken on it, so a close that fails loses nothing.
			lock.Close()
			// Ignored: the runtime builds without the lock either way, and notes are the only place it says why.
			fmt.Fprintf(notes, "native: building runtime %s without its lock: %v\n", key, flockError)
			return func() {
				// No lock was taken, so there is nothing to release.
			}
		}
		if time.Now().After(deadline) {
			// Ignored: the file holds nothing and no lock was taken on it, so a close that fails loses nothing.
			lock.Close()
			// Ignored: the runtime builds without the lock either way, and notes are the only place it says why.
			fmt.Fprintf(
				notes,
				"native: building runtime %s without its lock: another process held it past %s\n",
				key,
				runtimeLockWait,
			)
			return func() {
				// No lock was taken, so there is nothing to release.
			}
		}
		time.Sleep(runtimeLockPoll)
	}
}
