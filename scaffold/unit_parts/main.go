// Command unit_parts prints adamic_admission_delta's key, its wide reasons and its parts as one JSON line, keyed in the
// working directory's tree under the floor none, the tree being its own base. Scaffold for #47dy1wx, never landed.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

func main() {
	if runError := run(); runError != nil {
		fmt.Fprintln(os.Stderr, "unit_parts:", runError)
		os.Exit(1)
	}
}

func run() error {
	root, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return workingDirectoryError
	}
	executors, executorsError := os.ReadFile(filepath.Join(root, filepath.FromSlash(reads_lines.ExecutorsPath)))
	if executorsError != nil {
		return executorsError
	}
	compilerMap, mapError := os.ReadFile(filepath.Join(root, filepath.FromSlash(compiler_census.MapPath)))
	if mapError != nil {
		return mapError
	}
	keyer, openError := unit_key.Open(root, closure.RunCommand, unit_key.Policy{
		BaseExecutors:        executors,
		CandidateExecutors:   executors,
		BaseCompilerMap:      compilerMap,
		CandidateCompilerMap: compilerMap,
	})
	if openError != nil {
		return openError
	}
	result, keyError := keyer.Key(
		unit_key.Shared{Floor: unit_key.FloorNone, Tools: map[string]string{"measure": "measure"}, GateInputs: "measure"},
		unit_key.Unit{Package: "github.com/system-inc/adamic/go/command/adamic_admission_delta"},
	)
	if keyError != nil {
		return keyError
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"key":          result.Key,
		"wide":         result.Wide,
		"modulesWhole": result.ModulesWhole,
		"parts":        result.Parts,
	})
}
