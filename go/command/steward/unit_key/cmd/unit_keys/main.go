// Command unit_keys prints the key of every package with tests in the tree it runs in, one JSON line a package, in
// package order: {"package", "key", "wide", "modulesWhole"} for a package it keys, {"package", "refusal"} for one the
// key refuses (a unit that refuses runs), and a last line {"summary": {...}} counting both. It is how the share of
// packages whose key a change leaves alone is measured, by printing the keys of a change's base and of its head and
// comparing them:
//
//	go run ./go/command/steward/unit_key/cmd/unit_keys -floor exec
//
// The tree's own executors.txt, compiler map and product order are the candidate's policy. -base-executors,
// -base-compiler-map and -base-product-order name the base's files when the tree is a head, so its key holds the
// base's lines and the head's together as a merge's does; without them the tree is its own base.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// measuredGateInputs and measuredTool stand for what a measure holds the same for every tree: the gate's inputs and the
// toolchain, which a comparison of two trees' keys must not move.
const (
	measuredGateInputs = "measure"
	measuredTool       = "measure"
)

// packageLine is one package's line of the output.
type packageLine struct {
	Package string   `json:"package"`
	Key     string   `json:"key,omitempty"`
	Wide    []string `json:"wide,omitempty"`
	Refusal string   `json:"refusal,omitempty"`
	// ModulesWhole is why the unit's Go modules are keyed by their module files whole, not by entries.
	ModulesWhole string `json:"modulesWhole,omitempty"`
	// Held are the unit's product inputs the floor can't read, each of which holds it from reuse.
	Held []string `json:"held,omitempty"`
}

// summaryLine is the output's last line.
type summaryLine struct {
	Summary struct {
		Floor    string `json:"floor"`
		Packages int    `json:"packages"`
		Keyed    int    `json:"keyed"`
		Wide     int    `json:"wide"`
		Refused  int    `json:"refused"`
		// ModulesWhole counts the units keyed by their module files whole.
		ModulesWhole int `json:"modulesWhole"`
		// Held counts the units held from reuse by a product input the floor can't read.
		Held int `json:"held"`
	} `json:"summary"`
}

func main() {
	floor := flag.String("floor", string(unit_key.FloorExec), "the floor the keys are made under: none or exec")
	baseExecutors := flag.String("base-executors", "", "the base's executors.txt, when the tree is a head")
	baseCompilerMap := flag.String("base-compiler-map", "", "the base's compiler map, when the tree is a head")
	baseProductOrder := flag.String("base-product-order", "", "the base's product order, when the tree is a head")
	flag.Parse()
	if runError := run(unit_key.Floor(*floor), *baseExecutors, *baseCompilerMap, *baseProductOrder); runError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "unit_keys:", runError)
		os.Exit(1)
	}
}

// run keys every package with tests in the working directory's tree and prints the lines.
func run(
	floor unit_key.Floor,
	baseExecutorsPath string,
	baseCompilerMapPath string,
	baseProductOrderPath string,
) error {
	root, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return workingDirectoryError
	}
	candidateExecutors, executorsError := readOptional(
		filepath.Join(root, filepath.FromSlash(reads_lines.ExecutorsPath)),
	)
	if executorsError != nil {
		return executorsError
	}
	candidateCompilerMap, mapError := readOptional(filepath.Join(root, filepath.FromSlash(compiler_census.MapPath)))
	if mapError != nil {
		return mapError
	}
	candidateProductOrder, orderError := readOptional(
		filepath.Join(root, filepath.FromSlash(unit_key.ProductOrderPath)),
	)
	if orderError != nil {
		return orderError
	}
	policy := unit_key.Policy{
		BaseExecutors:         candidateExecutors,
		CandidateExecutors:    candidateExecutors,
		BaseCompilerMap:       candidateCompilerMap,
		CandidateCompilerMap:  candidateCompilerMap,
		BaseProductOrder:      candidateProductOrder,
		CandidateProductOrder: candidateProductOrder,
	}
	if baseExecutorsPath != "" {
		if policy.BaseExecutors, executorsError = readOptional(baseExecutorsPath); executorsError != nil {
			return executorsError
		}
	}
	if baseCompilerMapPath != "" {
		if policy.BaseCompilerMap, mapError = readOptional(baseCompilerMapPath); mapError != nil {
			return mapError
		}
	}
	if baseProductOrderPath != "" {
		if policy.BaseProductOrder, orderError = readOptional(baseProductOrderPath); orderError != nil {
			return orderError
		}
	}
	keyer, openError := unit_key.Open(root, closure.RunCommand, policy)
	if openError != nil {
		return openError
	}
	shared := unit_key.Shared{
		Floor:      floor,
		Tools:      map[string]string{"measure": measuredTool},
		GateInputs: measuredGateInputs,
	}
	encoder := json.NewEncoder(os.Stdout)
	var summary summaryLine
	summary.Summary.Floor = string(floor)
	for _, importPath := range keyer.Packages() {
		summary.Summary.Packages++
		line := packageLine{Package: importPath}
		result, keyError := keyer.Key(shared, unit_key.Unit{Package: importPath})
		switch {
		case keyError != nil:
			line.Refusal = keyError.Error()
			summary.Summary.Refused++
		default:
			line.Key = result.Key
			line.Wide = result.Wide
			line.ModulesWhole = result.ModulesWhole
			line.Held = result.Held
			if len(result.Held) > 0 {
				summary.Summary.Held++
			}
			if result.ModulesWhole != "" {
				summary.Summary.ModulesWhole++
			}
			summary.Summary.Keyed++
			if len(result.Wide) > 0 {
				summary.Summary.Wide++
			}
		}
		if encodeError := encoder.Encode(line); encodeError != nil {
			return encodeError
		}
	}
	return encoder.Encode(summary)
}

// readOptional is the file's bytes, or none when the tree doesn't hold it: a policy file that isn't there declares
// nothing, and unit_key.Open refuses the tree that must have it.
func readOptional(path string) ([]byte, error) {
	content, readError := os.ReadFile(path)
	if os.IsNotExist(readError) {
		return nil, nil
	}
	return content, readError
}
