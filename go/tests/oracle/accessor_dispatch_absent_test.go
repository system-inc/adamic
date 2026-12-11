package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A presence read of an optional field that finishAccessors rewrites into a getter dispatcher keeps the
// read's Absent in the dispatcher's fallback, so a plain literal without the field reads as absent, as
// Node does, natively, sanitized and on JavaScript (#4gpbn7w). On main 2f327160 the fallback was a bare
// Property, and the `{}` row read past the literal's allocation (ASan heap-buffer-overflow, release
// printing Node's answer by luck). Mutant (go/compiler/lower/accessor-dispatch-absent.mutants.md): the
// fallback's Absent dropped, which reds both programs' sanitized runs.
func TestAccessorDispatchAbsentAgreesWithNode(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/accessor_dispatch_absent"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".a") && !strings.HasSuffix(entry.Name(), ".ts") {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			loomViewsDAgrees(test, directory+"/"+entry.Name())
		})
	}
	if programs != 4 {
		test.Fatalf(
			"%d programs in %s, want 4: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}
