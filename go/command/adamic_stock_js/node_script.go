package main

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// transpileScript is the Node script that runs tsc's own transpiler and parser for the tool (transpile.cjs).
//
//go:embed transpile.cjs
var transpileScript []byte

// batchBytes bounds what one Node run is handed, since Node reads its input as one string, which it can't make past
// half a gigabyte.
const batchBytes = 64 << 20

// nodeScript is how the tool runs transpile.cjs: the script written into scratch, run by Node, as tools find and run
// it, in root with variables, which name on NODE_PATH the directory holding the typescript package it requires. The
// tool's own is processNodeScript's; a test hands tools that replay what Node once said.
type nodeScript struct {
	root      string
	scratch   string
	tools     steward.ToolRunner
	variables []string
}

// processNodeScript is the tool's nodeScript over the repository at root: Node found as the toolchain finds a tool,
// run by the process, with the toolchain's environment and NODE_PATH naming adamic/language/api's install, whose
// typescript is pinned (stage3ApiPackages).
func processNodeScript(root string, scratch string) nodeScript {
	return nodeScript{
		root:      root,
		scratch:   scratch,
		tools:     steward.ToolRunner{Find: toolchain.Path, Run: steward.FromProcess().Tools.Run},
		variables: toolchain.Environment("PWD="+root, "NODE_PATH="+stage3ApiPackages(root)),
	}
}

// stage3ApiPackages is the directory of adamic/language/api's install under the repository at root, whose typescript
// the adapters are applied with.
func stage3ApiPackages(root string) string {
	return filepath.Join(root, "adamic/language", "api", "node_modules")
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
	node, findError := script.tools.Find("node")
	if findError != nil {
		return nil, fmt.Errorf("no node to run %s with: %w", scriptPath, findError)
	}
	var output bytes.Buffer
	var standardError strings.Builder
	exit, runError := script.tools.Run(context.Background(), steward.ToolCommand{
		Path:           node,
		Arguments:      commandArguments,
		Directory:      script.root,
		Variables:      script.variables,
		StandardInput:  strings.NewReader(""),
		StandardOutput: &output,
		StandardError:  &standardError,
	})
	if runError != nil {
		return nil, fmt.Errorf("node %s %s couldn't run: %w", scriptPath, mode, runError)
	}
	awaitOutput(exit)
	if exit.Code != 0 {
		return nil, fmt.Errorf("node %s %s exited %d: %s", scriptPath, mode, exit.Code,
			strings.TrimSpace(standardError.String()))
	}
	return output.Bytes(), nil
}

// awaitOutput waits for the rest of what a run said once it has exited, and stops reading output something it started
// holds open past steward's bound for it, as steward's own runs do.
func awaitOutput(exit steward.ToolExit) {
	if exit.OutputEnded == nil {
		return
	}
	select {
	case <-exit.OutputEnded:
	case <-time.After(steward.DefaultHeldOutputBound):
		if exit.StopReading != nil {
			exit.StopReading()
		}
		<-exit.OutputEnded
	}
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
