//go:build linux && !mips && !mipsle && !mips64 && !mips64le

package build_cache

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// The kernel's numbers closedProof asks with, which package syscall doesn't export. faccessat2's call number is 439 on
// every architecture this file builds for; mips numbers its calls apart, so it builds closed_other.go instead. W_OK is
// writeAccess (system.go).
const (
	statfsReadOnly      = 0x1   // ST_RDONLY
	faccessat2Call      = 439   // SYS_faccessat2, Linux 5.8
	effectiveIdentities = 0x200 // AT_EACCESS
	currentDirectory    = -100  // AT_FDCWD
)

// closedProof is how root is proven closed to this process, or why it isn't: closedProofWith over this machine's own
// reads.
func closedProof(root string) (string, error) {
	return closedProofWith(root, closureReads{
		readOnlyMount: func(path string) bool {
			var mount syscall.Statfs_t
			return syscall.Statfs(path, &mount) == nil && uint64(mount.Flags)&statfsReadOnly != 0
		},
		mountInfo: func() ([]byte, error) { return os.ReadFile("/proc/self/mountinfo") },
		status:    func() ([]byte, error) { return os.ReadFile("/proc/self/status") },
		owner:     ownerOf,
		writable:  writableByThisProcess,
	})
}

// ownerOf is the uid owning path, the path itself and never what a link names (lstat).
func ownerOf(path string) (int, error) {
	var stat syscall.Stat_t
	if lstatError := syscall.Lstat(path, &stat); lstatError != nil {
		return 0, lstatError
	}
	return int(stat.Uid), nil
}

// writableByThisProcess asks the kernel whether this process's effective uid and groups may write path: faccessat2 with
// AT_EACCESS, called directly rather than through syscall.Faccessat, which tries faccessat2 too but, where the kernel
// or a seccomp filter refuses it, judges by mode bits instead, which an access control list granting a write gets
// past. The kernel's answer weighs access control lists and a read-only mount (`EROFS`). `EPERM` is faccessat2 refused
// by a seccomp filter as often as an immutable file, so it proves nothing, as `ENOSYS` doesn't.
func writableByThisProcess(path string) (bool, error) {
	switch faccessat2Error := faccessat2(path, writeAccess, effectiveIdentities); {
	case faccessat2Error == nil:
		return true, nil
	case errors.Is(faccessat2Error, syscall.EACCES), errors.Is(faccessat2Error, syscall.EROFS):
		return false, nil
	case errors.Is(faccessat2Error, syscall.ENOSYS), errors.Is(faccessat2Error, syscall.EPERM):
		return false, fmt.Errorf(
			"faccessat2 answers %w, and mode bits alone would miss an ACL that grants a write",
			faccessat2Error,
		)
	default:
		return false, faccessat2Error
	}
}

// faccessat2 asks the kernel whether this process may access path with mode, relative to the working directory.
func faccessat2(path string, mode, flags int) error {
	name, bytePointerFromStringError := syscall.BytePtrFromString(path)
	if bytePointerFromStringError != nil {
		return bytePointerFromStringError
	}
	// A variable, since the constant -100 can't convert to uintptr; the kernel reads the word back as an int.
	directory := currentDirectory
	if _, _, errno := syscall.Syscall6(
		faccessat2Call,
		uintptr(directory),
		// Unsafe: name points into a byte slice this frame holds, and the pointer converts inside the Syscall6 call,
		// which keeps its referent alive and unmoved until the call returns.
		uintptr(unsafe.Pointer(name)),
		uintptr(mode),
		uintptr(flags),
		0,
		0,
	); errno != 0 {
		return errno
	}
	return nil
}
