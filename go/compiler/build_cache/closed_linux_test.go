//go:build linux && !mips && !mipsle && !mips64 && !mips64le

package build_cache

import (
	"os"
	"path/filepath"
	"testing"
)

// The kernel's own answer, asked live: a directory this process made is writable to it (the writable-directory case),
// and a file it made read-only, in a directory it made read-only, isn't. Skipped as root, whose access ignores mode
// bits.
// Mutant: writableByThisProcess's `case err == nil:` answering `return false, nil`: "a directory it made" goes red.
func TestTheKernelAnswersWhatThisProcessMayWrite(test *testing.T) {
	test.Parallel()
	if os.Geteuid() == 0 {
		test.Skip("running as root, whose access ignores mode bits, so nothing here is closed to it")
	}
	directory := test.TempDir()
	closed := filepath.Join(directory, "closed")
	write(test, closed, "file.c", "int file;\n")
	file := filepath.Join(closed, "file.c")
	if changeModeError := os.Chmod(file, 0o444); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	if changeModeError := os.Chmod(closed, 0o555); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	test.Cleanup(func() {
		if changeModeError := os.Chmod(closed, 0o755); changeModeError != nil {
			test.Error(changeModeError)
		}
	})
	for _, each := range []struct {
		name, path string
		writable   bool
	}{
		{"a directory it made", directory, true},
		{"a read-only file in a read-only directory", file, false},
	} {
		if writable, writableByThisProcessError := writableByThisProcess(
			each.path,
		); writableByThisProcessError != nil || writable != each.writable {
			test.Errorf("%s: writable %t (%v), want %t", each.name, writable, writableByThisProcessError, each.writable)
		}
	}
}
