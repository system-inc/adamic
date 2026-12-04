// Command dependencies prints the compiler dependency census of the repository it runs in, as the version-1 map of
// cloud/fast-gate/compiler-dependencies.json: {"version": 1, "packages": {directory: [the compiler's packages]}}. The
// gate's readers run it on a tree in place of that hand-kept list (#ng0ksed):
//
//	go run ./internal/compiler_census/cmd/dependencies
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/system-inc/adamic/internal/compiler_census"
)

func main() {
	root, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "dependencies:", workingDirectoryError)
		os.Exit(1)
	}
	packages, dependenciesError := compiler_census.Dependencies(root)
	if dependenciesError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "dependencies:", dependenciesError)
		os.Exit(1)
	}
	encoded, encodeError := json.MarshalIndent(map[string]any{"version": 1, "packages": packages}, "", "  ")
	if encodeError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "dependencies:", encodeError)
		os.Exit(1)
	}
	if _, printError := fmt.Println(string(encoded)); printError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "dependencies: writing the census:", printError)
		os.Exit(1)
	}
}
