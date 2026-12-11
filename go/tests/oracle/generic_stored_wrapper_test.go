package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A generic body that stores a wrapper, host.create = () => original(), is lowered per instance with
// its T read from the call's own instantiation when T stands only inside an anonymous object's
// property, which inference by reference and signature never reaches (tsc's executeCommandLine.ts:984,
// the Seats scout's reduction, #vks2w2y). wrapper is the reduction, wrapper_union the same with T a
// boxed union, and wrapper_two two instances of one body; each agrees with Node natively, sanitized
// and on the JavaScript backend, and leaks nothing.
func TestGenericStoredWrapperAgrees(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"wrapper.ts", "wrapper_union.ts", "wrapper_two.ts"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			generatorAgrees(test, "go/tests/oracle/testdata/generic_stored_wrapper/"+name)
		})
	}
}

// widened is the generic-body-rigid twin (documentation/rulings.md, the generic body): T read from the call
// must not loosen T's rigidity inside the body, so host seen as { create: () => string | number } and
// written a concrete arrow through that view stays refused at compile time, as the invariant-mutable widening
// at the view's declaration (2:53).
func TestGenericStoredWrapperWidenedIsRefused(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/generic_stored_wrapper/widened.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, path)
	var refused *lower.Refused
	if !errors.As(loweredError, &refused) {
		test.Fatalf("widened.ts: got %v, want a *lower.Refused", loweredError)
	}
	if !strings.HasSuffix(refused.Where, "widened.ts:2:53") || !strings.HasPrefix(
		refused.What,
		"a value of type { create: () => T; } seen as { create: () => string | number; }",
	) {
		test.Fatalf("widened.ts: Refused at %s: %q, want the widening at 2:53", refused.Where, refused.What)
	}
}
