package count_products

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/lean_census"
)

// loweringPackages are the packages the measuring may never import, each with every package under it:
// go/compiler/lower, which turns source into IR, go/compiler/javascript, the other backend, and go/tests/oracle, whose
// tests key the rows and whose recipe a count must not hold. A count's key holds this package's whole import closure
// (leanRecipeOf), so one import of any would put its every edit back in all 16 shards' keys, the cost this package
// exists to cut (#a4frknq).
var loweringPackages = []string{
	lean_census.ModulePath + "/go/compiler/lower",
	lean_census.ModulePath + "/go/compiler/javascript",
	lean_census.ModulePath + "/go/tests/oracle",
}

// This package, its own files without its tests, imports no package that lowers, directly or through another: go list's
// dependencies of it name none of loweringPackages, nor any package under one, but this one. Its line in
// go/command/steward/policy/compiler-dependencies.json is the compiler it does link, through go/compiler/native.
// Mutant: a blank import of go/compiler/lower in run.go, which this names.
func TestTheMeasuringImportsNothingThatLowers(test *testing.T) {
	test.Parallel()
	var found []string
	for _, dependency := range dependencies(test) {
		if dependency == importPath {
			continue
		}
		for _, lowering := range loweringPackages {
			if dependency == lowering || strings.HasPrefix(dependency, lowering+"/") {
				found = append(found, dependency)
			}
		}
	}
	if len(found) > 0 {
		test.Fatalf(
			"go/tests/oracle/count_products imports what lowers, so every edit of it moves every count's key: %s",
			strings.Join(found, ", "),
		)
	}
}
