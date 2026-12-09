package main

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/compiler/toolchain"
)

// transpileScript is the Node script that runs tsc's own transpiler and parser for the tool (transpile.cjs).
//
//go:embed transpile.cjs
var transpileScript []byte

// batchBytes bounds what one Node run is handed, since Node reads its input as one string, which it can't make past
// half a gigabyte.
const batchBytes = 64 << 20

// nodeScript is how the tool runs transpile.cjs: the script written into scratch, run by Node from the repository
// at root with nodePath, the directory that holds the typescript package it requires, on its NODE_PATH: stage3/api's
// install, whose typescript is pinned (stage3ApiPackages), for the tool.
type nodeScript struct {
	root     string
	scratch  string
	nodePath string
}

// stage3ApiPackages is the directory of stage3/api's install under the repository at root, whose typescript the
// adapters are applied with.
func stage3ApiPackages(root string) string {
	return filepath.Join(root, "stage3", "api", "node_modules")
}

// run writes input, JSON, to inputName in the scratch, runs the script in mode with arguments and the input's path
// last, and answers the JSON it prints.
func (script nodeScript) run(mode string, arguments []string, inputName string, input []byte) ([]byte, error) {
	scriptPath := filepath.Join(script.scratch, "transpile.cjs")
	if writeError := os.WriteFile(scriptPath, transpileScript, 0o600); writeError != nil {
		return nil, writeError
	}
	inputPath := filepath.Join(script.scratch, inputName)
	if writeError := os.WriteFile(inputPath, input, 0o600); writeError != nil {
		return nil, writeError
	}
	commandArguments := append(append([]string{scriptPath, mode}, arguments...), inputPath)
	command := toolchain.CommandIn(script.root, "node", commandArguments...)
	command.Env = append(command.Env, "NODE_PATH="+script.nodePath)
	var standardError strings.Builder
	command.Stderr = &standardError
	output, runError := command.Output()
	if runError != nil {
		return nil, fmt.Errorf("node %s %s failed: %w: %s", scriptPath, mode, runError,
			strings.TrimSpace(standardError.String()))
	}
	return output, nil
}

// batches are the bounds of runs of items, each of at most batchBytes by size but for an item larger alone.
func batches(count int, size func(index int) int) [][2]int {
	var bounds [][2]int
	for start := 0; start < count; {
		end, total := start, 0
		for end < count && (end == start || total+size(end) <= batchBytes) {
			total += size(end)
			end++
		}
		bounds = append(bounds, [2]int{start, end})
		start = end
	}
	return bounds
}
