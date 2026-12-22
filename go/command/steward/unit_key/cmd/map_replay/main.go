// Command map_replay is a scaffold, never landed: what every package's key holds under each of unit_key.MeasureSteps,
// for each map named in the JSON file given, {"<name>": ["<package let go>", ...]}, one JSON object, the paths once and
// a bit mask a package. Every first step is held to the real key made under that very map.
package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

type held struct {
	Held    string              `json:"held"`
	Globs   []string            `json:"globs"`
	Folders []string            `json:"folders"`
	Waited  map[string][]string `json:"waited,omitempty"`
	Wide    []string            `json:"wide,omitempty"`
}

func must(failure error) {
	if failure != nil {
		fmt.Fprintln(os.Stderr, "FAIL", failure)
		os.Exit(1)
	}
}

func main() {
	root, rootError := os.Getwd()
	must(rootError)
	read := func(name string) []byte {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		must(readError)
		return content
	}
	var letGo map[string][]string
	must(json.Unmarshal(read(os.Args[1]), &letGo))
	executors, order := read(reads_lines.ExecutorsPath), read(unit_key.ProductOrderPath)
	shared := unit_key.Shared{Floor: unit_key.FloorNone, Tools: map[string]string{"measure": "measure"}, GateInputs: "measure"}
	at := map[string]int{}
	var paths []string
	sides := map[string]map[string]held{}
	var said map[string]reads_lines.MeasuredFile
	apart := 0
	for _, name := range slices.Sorted(maps.Keys(letGo)) {
		var compilerMap map[string]any
		must(json.Unmarshal(read(compiler_census.MapPath), &compilerMap))
		packages := compilerMap["packages"].(map[string]any)
		for _, free := range letGo[name] {
			if packages[free] == nil {
				must(fmt.Errorf("%s isn't on the map", free))
			}
			delete(packages, free)
		}
		content, marshalError := json.Marshal(compilerMap)
		must(marshalError)
		keyer, openError := unit_key.Open(root, closure.RunCommand, unit_key.Policy{
			BaseExecutors: executors, CandidateExecutors: executors, BaseCompilerMap: content,
			CandidateCompilerMap: content, BaseProductOrder: order, CandidateProductOrder: order,
		})
		must(openError)
		if said == nil {
			paths = slices.Clone(keyer.Tree().Paths())
			for index, file := range paths {
				at[file] = index
			}
			measured, saidError := reads_lines.MeasureTestFiles(root, paths)
			must(saidError)
			said = measured
		}
		wide := 0
		for _, importPath := range keyer.Packages() {
			unit := strings.TrimPrefix(importPath, keyer.Module()+"/")
			result, keyError := keyer.Key(shared, unit_key.Unit{Package: importPath})
			must(keyError)
			if len(result.Wide) > 0 {
				wide++
				fmt.Fprintln(os.Stderr, "WIDE", name, unit, result.Wide[0])
			}
			for index, step := range unit_key.MeasureSteps {
				measured, measureError := keyer.Measure(importPath, step, said)
				must(measureError)
				if index == 0 {
					missing, more := 0, 0
					for file := range result.Declared.Files {
						if _, has := measured.Files[file]; !has {
							missing++
						}
					}
					for file := range measured.Files {
						if _, has := result.Declared.Files[file]; !has {
							more++
						}
					}
					if missing+more > 0 {
						apart++
						fmt.Fprintf(os.Stderr, "APART %s %s: the real key holds %d the measure doesn't, the measure %d the key doesn't\n", name, unit, missing, more)
					}
				}
				if unit == "go/command/steward/outcomes" {
					by := map[string]int{}
					for file, why := range measured.Files {
						if strings.HasPrefix(file, "go/tests/oracle/") {
							by[why]++
						}
					}
					fmt.Fprintf(os.Stderr, "ORACLE FILES %s | %s, %s: %v; counts_test.go by %q\n", name, step.Name, unit, by, measured.Files["go/tests/oracle/counts_test.go"])
				}
				mask := new(big.Int)
				for _, files := range []map[string]string{measured.Files, result.Beyond.Files} {
					for file := range files {
						place, known := at[file]
						if !known {
							place = len(paths)
							at[file] = place
							paths = append(paths, file)
						}
						mask.SetBit(mask, place, 1)
					}
				}
				side := name + " | " + step.Name
				if sides[side] == nil {
					sides[side] = map[string]held{}
				}
				sides[side][unit] = held{Held: mask.Text(16), Globs: measured.Globs, Folders: measured.Folders,
					Waited: measured.Waited, Wide: result.Wide}
			}
		}
		fmt.Fprintf(os.Stderr, "%s: %d let go, %d packages, %d wide\n", name, len(letGo[name]), len(keyer.Packages()), wide)
	}
	fmt.Fprintln(os.Stderr, "keys apart from the real one:", apart)
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"paths": paths, "sides": sides}))
}
