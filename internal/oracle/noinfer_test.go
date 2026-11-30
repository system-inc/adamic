package oracle

import (
	"path/filepath"
	"testing"
)

// A NoInfer<T> is stored, read and judged as T (#dwr9t5a): noinfer.ts holds tsc's shape, a generic
// function over readonly NoInfer<S>[] whose loop reads each element (family 188's road for
// createSymbolTable), called with and without a type argument, beside NoInfer around an array of arrays,
// in a union and in an object's field. It lowers and agrees with Node on sanitized native and the
// JavaScript backend. Mutants (internal/lower/noinfer.mutants.md): withoutNoInfer returning its argument
// as it is stops it at make's loop, "an array of NoInfer<Sized>"; inferTypes comparing a NoInfer as it is
// leaves total's T unread, and its inner loop stops at "an array of T".
func TestNoInferIsItsType(t *testing.T) {
	t.Parallel()
	path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/noinfer/noinfer.ts"))
	if err != nil {
		t.Fatal(err)
	}
	truth := onNode(t, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 || len(truth.stdout) == 0 {
		t.Fatalf("Node: %+v", truth)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	sanitized, _ := nativelyUncached(t, program)
	for _, got := range []run{sanitized, onJavaScriptBackend(t, program)} {
		if difference := disagreement(truth, got); difference != "" {
			t.Fatal(difference)
		}
	}
}
