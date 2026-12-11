package native

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// TestUnknownElementStopWordsAreIrs holds the C runtime's spelling of the unknown[] element backstop to
// ir.UnknownElementRepresentationStop, which the JavaScript backend quotes and the admission delta's
// runtimeNotYetKeyless names. The runtime is a leaf that imports no compiler package, so it spells the
// words as its own literal, and a reword on one side would split the backends (Compiler's should on
// #v6st7tf).
func TestUnknownElementStopWordsAreIrs(test *testing.T) {
	test.Parallel()
	source, readFileError := native_runtime.Sources.ReadFile("c/view_unions_untagged.c")
	if readFileError != nil {
		test.Fatal(readFileError)
	}
	if want := `"` + ir.UnknownElementRepresentationStop + `"`; !strings.Contains(string(source), want) {
		test.Fatalf("view_unions_untagged.c doesn't spell the unknown[] element backstop as %s", want)
	}
}
