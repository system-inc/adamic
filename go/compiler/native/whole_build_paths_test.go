package native

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// A sanitized whole build's binary names no temporary object of clang's (Tests, from Compiler, Oct 12): on macOS ld's
// debug map names each object it links with debug info by its path, and a compile and link in one call linked main.c's
// object from `$TMPDIR/main-<random>.o`, random per build. Compiled first to main.o and linked by that name, the debug
// map names it main.o alone. On Linux the linker names no input, so this holds there either way. Mutant (on macOS):
// main.c compiled and linked in one call again (the debug map names clang's temporary object).
func TestAWholeBuildNamesNoTemporaryObject(test *testing.T) {
	test.Parallel()
	binary := filepath.Join(test.TempDir(), "whole")
	if buildError := Build(splitProbe, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	content, readError := os.ReadFile(binary)
	if readError != nil {
		test.Fatal(readError)
	}
	if temporary := regexp.MustCompile(`main-[0-9A-Za-z]+\.o`).Find(content); temporary != nil {
		test.Errorf("the binary names clang's temporary object %s", temporary)
	}
	if goruntime.GOOS == "darwin" && !bytes.Contains(content, []byte("\x00main.o\x00")) {
		test.Error("the binary's debug map doesn't name main.o by that name alone")
	}
}
