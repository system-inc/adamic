// import_clean removes imports left unused by scratch overlay rewrites.
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"strconv"

	"golang.org/x/tools/go/ast/astutil"
)

func clean(source []byte) ([]byte, error) {
	fs := token.NewFileSet()
	file, parseFileError := parser.ParseFile(fs, "overlay.go", source, parser.ParseComments)
	if parseFileError != nil {
		return nil, parseFileError
	}
	for _, spec := range append(file.Imports[:0:0], file.Imports...) {
		path, unquoteError := strconv.Unquote(spec.Path.Value)
		if unquoteError != nil {
			return nil, unquoteError
		}
		// Blank and dot imports cannot be judged by selector use; preserve their semantics.
		if spec.Name != nil && (spec.Name.Name == "_" || spec.Name.Name == ".") {
			continue
		}
		if !astutil.UsesImport(file, path) {
			name := ""
			if spec.Name != nil {
				name = spec.Name.Name
			}
			astutil.DeleteNamedImport(fs, file, name, path)
		}
	}
	var output bytes.Buffer
	if nodeError := format.Node(&output, fs, file); nodeError != nil {
		return nil, nodeError
	}
	return output.Bytes(), nil
}

func main() {
	if runError := run(os.Args[1:]); runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "import_clean:", runError)
		os.Exit(1)
	}
}

// run cleans each file at paths in place, stopping at the first it can't read, clean or write back.
func run(paths []string) error {
	for _, path := range paths {
		source, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		output, cleanError := clean(source)
		if cleanError != nil {
			return fmt.Errorf("%s: %w", path, cleanError)
		}
		if writeError := os.WriteFile(path, output, 0o600); writeError != nil {
			return writeError
		}
	}
	return nil
}
