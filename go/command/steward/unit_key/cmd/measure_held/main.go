// Command measure_held is a scaffold, never landed: it writes what every package's key holds under each of
// unit_key.MeasureSteps as one JSON object, the paths once and a bit mask a package, and says on standard error how the
// first step compares with the real key, and what keeps each compiler's test files.
package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path"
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
	executors, compilerMap, order := read(reads_lines.ExecutorsPath), read(compiler_census.MapPath), read(unit_key.ProductOrderPath)
	keyer, openError := unit_key.Open(root, closure.RunCommand, unit_key.Policy{
		BaseExecutors: executors, CandidateExecutors: executors, BaseCompilerMap: compilerMap,
		CandidateCompilerMap: compilerMap, BaseProductOrder: order, CandidateProductOrder: order,
	})
	must(openError)
	said, saidError := reads_lines.MeasureTestFiles(root, keyer.Tree().Paths())
	must(saidError)
	counts := map[string][6]int{}
	for file, each := range said {
		row := counts[path.Dir(file)]
		row[0]++
		switch {
		case each.Unplaced:
			row[1]++
		case each.Product:
			row[2]++
		case each.Unknown:
			row[3]++
		case each.Spelled:
			row[4]++
		default:
			row[5]++
		}
		counts[path.Dir(file)] = row
	}
	for _, directory := range slices.Sorted(maps.Keys(counts)) {
		row := counts[directory]
		if row[0] > 9 {
			fmt.Fprintf(os.Stderr, "TESTFILES %s: %d, unplaced %d, product %d, unknown %d, spelled %d, leave %d\n", directory,
				row[0], row[1], row[2], row[3], row[4], row[5])
		}
	}
	paths := keyer.Tree().Paths()
	at := map[string]int{}
	for index, file := range paths {
		at[file] = index
	}
	var extra []string
	shared := unit_key.Shared{Floor: unit_key.FloorNone, Tools: map[string]string{"measure": "measure"}, GateInputs: "measure"}
	sides := map[string]map[string]held{}
	apart := 0
	for _, importPath := range keyer.Packages() {
		name := strings.TrimPrefix(importPath, keyer.Module()+"/")
		result, keyError := keyer.Key(shared, unit_key.Unit{Package: importPath})
		must(keyError)
		if len(result.Wide) > 0 {
			fmt.Fprintln(os.Stderr, "WIDE", name)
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
					fmt.Fprintf(os.Stderr, "APART %s: the real key holds %d the measure doesn't, the measure %d the key doesn't\n", name, missing, more)
				}
			}
			mask := new(big.Int)
			for _, files := range []map[string]string{measured.Files, result.Beyond.Files} {
				for file := range files {
					place, known := at[file]
					if !known {
						place = len(paths) + len(extra)
						at[file] = place
						extra = append(extra, file)
					}
					mask.SetBit(mask, place, 1)
				}
			}
			if sides[step.Name] == nil {
				sides[step.Name] = map[string]held{}
			}
			sides[step.Name][name] = held{Held: mask.Text(16), Globs: measured.Globs, Folders: measured.Folders, Waited: measured.Waited}
		}
	}
	fmt.Fprintln(os.Stderr, "packages apart from the real key in the first step:", apart)
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"paths": append(slices.Clone(paths), extra...), "sides": sides}))
}
