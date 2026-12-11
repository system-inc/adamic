package oracle

import (
	"path/filepath"
	"testing"
)

// A NoInfer<T> is stored, read and judged as T (#dwr9t5a): noinfer.ts holds tsc's shape, a generic
// function over readonly NoInfer<S>[] whose loop reads each element (family 188's road for
// createSymbolTable), called with and without a type argument, beside NoInfer around an array of arrays,
// in a union and in an object's field. It lowers and agrees with Node on sanitized native and the
// JavaScript backend. Mutants (go/compiler/lower/noinfer.mutants.md): withoutNoInfer returning its argument
// as it is stops it at make's loop, "an array of NoInfer<Sized>"; inferTypes comparing a NoInfer as it is
// leaves total's T unread, and its inner loop stops at "an array of T".
func TestNoInferIsItsType(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/noinfer/noinfer.ts"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 || len(truth.stdout) == 0 {
		test.Fatalf("Node: %+v", truth)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	sanitized, _ := nativelyUncached(test, program)
	for _, got := range []run{sanitized, onJavaScriptBackend(test, program)} {
		if difference := disagreement(truth, got); difference != "" {
			test.Fatal(difference)
		}
	}
}
