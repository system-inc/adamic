// Command dependencies prints the compiler map of the repository it runs in, as compiler_census.Map generates it: the
// version-1 map of go/command/steward/policy/compiler-dependencies.json, {"version": 1, "packages": {directory: [the
// directories its tests depend on]}, "launchers": {...}}. With -write it writes that file in place, the one way it
// changes, since go/internal/compiler_census's TestTheCompilerMapIsGenerated reds any other bytes (#ng0ksed):
//
//	go run ./go/internal/compiler_census/cmd/dependencies -write
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/internal/compiler_census"
)

func main() {
	write := flag.Bool("write", false, "write "+compiler_census.MapPath+" instead of printing it")
	flag.Parse()
	root, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "dependencies:", workingDirectoryError)
		os.Exit(1)
	}
	compilerMap, mapError := compiler_census.Map(root)
	if mapError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "dependencies:", mapError)
		os.Exit(1)
	}
	encoded, encodeError := compilerMap.Encoded()
	if encodeError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "dependencies:", encodeError)
		os.Exit(1)
	}
	if *write {
		if writeError := os.WriteFile(
			filepath.Join(root, filepath.FromSlash(compiler_census.MapPath)),
			encoded,
			0o644,
		); writeError != nil {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "dependencies: writing the map:", writeError)
			os.Exit(1)
		}
		return
	}
	if _, printError := os.Stdout.Write(encoded); printError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "dependencies: writing the map:", printError)
		os.Exit(1)
	}
}
