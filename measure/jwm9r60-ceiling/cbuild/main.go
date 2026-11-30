// cbuild builds a C file the way `adamic build` builds a native release binary, so a hand-edited copy of the C that
// `adamic c` prints can be timed beside the program it came from (#jwm9r60's ceiling row, never lands).
//
//	go run ./measure/jwm9r60-ceiling/cbuild <in.c> <out>
//
// The options are cmd/adamic's for a plain `adamic build <file> -o <out>` (buildWithNativeExports): a release build,
// the Program region only when ADAMIC_PROGRAM_REGION=1 asks for it, and no target, count, debug or sanitizer. The
// C `adamic c` prints is the C that build compiles, since the emitter reads only Debug and FirstLinkTraps from the
// options and a release build sets neither.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	// Loom's jobserver bounds every clang this command's native build runs, as it does adamic's.
	_ "github.com/system-inc/adamic/internal/ccjobserver"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: cbuild <in.c> <out>")
		os.Exit(2)
	}
	source, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "cbuild: %v\n", err)
		os.Exit(1)
	}
	// native links inside its own temporary directory, so a relative output would name a path in there.
	output, err := filepath.Abs(os.Args[2])
	if err != nil {
		fmt.Fprintf(os.Stderr, "cbuild: -o %s: %v\n", os.Args[2], err)
		os.Exit(3)
	}
	options := native_runtime.Options{Release: true, ProgramRegion: os.Getenv("ADAMIC_PROGRAM_REGION") == "1"}
	if err := native_runtime.ValidateOptions(options); err != nil {
		fmt.Fprintf(os.Stderr, "cbuild: %v\n", err)
		os.Exit(1)
	}
	if err := native.Build(string(source), output, options); err != nil {
		fmt.Fprintf(os.Stderr, "cbuild: %v\n", err)
		os.Exit(1)
	}
}
