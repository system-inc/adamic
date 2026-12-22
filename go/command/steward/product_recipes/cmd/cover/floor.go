package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/product_recipes/recipe_reads"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// anyInputs stands for the tools and the gate's inputs a key holds, which the floor doesn't read.
const anyInputs = "any"

// rerunsIn are the reruns the build floor lays to the functions of the tree at root, each package with tests keyed as a
// merge keys it, the tree its own base. A package the key refuses is tested at every merge whatever its recipes say, so
// it's passed over.
func rerunsIn(root string) (map[string]recipe_reads.Rerun, error) {
	policy := unit_key.Policy{}
	for _, file := range []struct {
		path      string
		base, own *[]byte
	}{
		{reads_lines.ExecutorsPath, &policy.BaseExecutors, &policy.CandidateExecutors},
		{compiler_census.MapPath, &policy.BaseCompilerMap, &policy.CandidateCompilerMap},
		{unit_key.ProductOrderPath, &policy.BaseProductOrder, &policy.CandidateProductOrder},
	} {
		contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.path)))
		if readError != nil && !errors.Is(readError, fs.ErrNotExist) {
			return nil, readError
		}
		*file.base, *file.own = contents, contents
	}
	keyer, openError := unit_key.Open(root, closure.RunCommand, policy)
	if openError != nil {
		return nil, openError
	}
	shared := unit_key.Shared{
		Floor:      unit_key.FloorNone,
		Tools:      map[string]string{anyInputs: anyInputs},
		GateInputs: anyInputs,
	}
	verdicts := map[string]build_floor.Verdict{}
	for _, importPath := range keyer.Packages() {
		if result, keyError := keyer.Key(shared, unit_key.Unit{Package: importPath}); keyError == nil {
			verdicts[importPath] = result.BuildSites
		}
	}
	return recipe_reads.RerunsOf(verdicts), nil
}
