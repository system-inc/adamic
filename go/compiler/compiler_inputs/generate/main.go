// Command generate refreshes the compiler input table: it writes compilerinputs_table.go in place from -root, or the
// file -output names, so the steward's generator reads what it makes without writing the tree it judges.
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
	output := flag.String("output", "", "where to write the table, the package's compilerinputs_table.go when empty")
	flag.Parse()
	table, generateError := compiler_inputs.Generate(*root)
	if generateError != nil {
		fail(generateError)
	}
	path := *output
	if path == "" {
		path = filepath.Join(*root, "go/compiler/compiler_inputs/compilerinputs_table.go")
	}
	if writeError := os.WriteFile(path, table, 0o644); writeError != nil {
		fail(writeError)
	}
}

func fail(sourceError error) {
	// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
	fmt.Fprintln(os.Stderr, sourceError)
	os.Exit(1)
}
