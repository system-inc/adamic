// Command generate refreshes the compiler input table.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
)

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	table, generateError := compiler_inputs.Generate(*root)
	if generateError != nil {
		fail(generateError)
	}
	path := filepath.Join(*root, "go/compiler/compiler_inputs/compilerinputs_table.go")
	if writeError := os.WriteFile(path, table, 0o644); writeError != nil {
		fail(writeError)
	}
}

func fail(sourceError error) {
	// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
	fmt.Fprintln(os.Stderr, sourceError)
	os.Exit(1)
}
