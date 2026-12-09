package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/compiler/toolchain"
)

// transpileScript is the Node script that emits each pair's JavaScript with tsc's own transpiler.
//
//go:embed transpile.cjs
var transpileScript []byte

// transpiler answers each source handed it as the JavaScript it emits, in the order handed.
type transpiler func(sources []fileSource) ([]fileSource, error)

// batchBytes bounds the sources one Node run is handed, since Node reads them as one string, which it can't make past
// half a gigabyte.
const batchBytes = 64 << 20

// nodeTranspiler is the transpiler Node runs with transpile.cjs, the typescript package stage3/api pins under root on
// its NODE_PATH and the adapted tree's src/tsconfig-base.json for its options, its files written into scratch, in runs
// of at most batchBytes of source each. It says on report which typescript it ran.
func nodeTranspiler(root string, tree string, scratch string, report func(version string)) transpiler {
	return func(sources []fileSource) ([]fileSource, error) {
		scriptPath := filepath.Join(scratch, "transpile.cjs")
		if writeError := os.WriteFile(scriptPath, transpileScript, 0o600); writeError != nil {
			return nil, writeError
		}
		var emitted []fileSource
		for start := 0; start < len(sources); {
			end, size := start, 0
			for end < len(sources) && (end == start || size+len(sources[end].Text) <= batchBytes) {
				size += len(sources[end].Text)
				end++
			}
			batch, batchError := runTranspile(root, tree, scratch, scriptPath, sources[start:end], report)
			if batchError != nil {
				return nil, batchError
			}
			emitted = append(emitted, batch...)
			start = end
		}
		return emitted, nil
	}
}

// runTranspile runs Node over one batch of sources and answers what it emits.
func runTranspile(
	root string,
	tree string,
	scratch string,
	scriptPath string,
	sources []fileSource,
	report func(version string),
) ([]fileSource, error) {
	encoded, encodeError := json.Marshal(sources)
	if encodeError != nil {
		return nil, encodeError
	}
	sourcesPath := filepath.Join(scratch, "sources.json")
	if writeError := os.WriteFile(sourcesPath, encoded, 0o600); writeError != nil {
		return nil, writeError
	}
	command := toolchain.CommandIn(root, "node", scriptPath, tree, sourcesPath)
	command.Env = append(command.Env, "NODE_PATH="+filepath.Join(root, "stage3", "api", "node_modules"))
	var standardError strings.Builder
	command.Stderr = &standardError
	output, runError := command.Output()
	if runError != nil {
		return nil, fmt.Errorf("node %s failed: %w: %s", scriptPath, runError,
			strings.TrimSpace(standardError.String()))
	}
	var answered struct {
		TypeScript string       `json:"typescript"`
		Emitted    []fileSource `json:"emitted"`
	}
	if decodeError := json.Unmarshal(output, &answered); decodeError != nil {
		return nil, fmt.Errorf("node %s answered no emit to read: %w", scriptPath, decodeError)
	}
	report(answered.TypeScript)
	return answered.Emitted, nil
}
