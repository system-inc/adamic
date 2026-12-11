package load

import (
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/bundled"
)

// IsLibrary's prefix, read once, is the library path itself (#715zjph). Mutant: libraryPrefix returning "", which
// makes every file a library file, and this goes red.
func TestLibraryPrefixIsTheLibraryPath(test *testing.T) {
	test.Parallel()
	if got, want := libraryPrefix(), bundled.LibPath().AsString(); got != want || got == "" {
		test.Fatalf("libraryPrefix() = %q, want bundled.LibPath() %q", got, want)
	}
}
