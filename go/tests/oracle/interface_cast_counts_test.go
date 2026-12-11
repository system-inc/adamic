package oracle

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/oracle/count_products"
)

// TestProduct_Adamic declares the stage 0 compiler interfaceCastCountCases runs, so this package's units are handed it;
// go/compiler/native's TestProduct_WasiCompiler builds it (build_cache.AdamicOwner), and this one finds it.
func TestProduct_Adamic(test *testing.T) {
	test.Parallel()
	build_cache.AdamicBuiltElsewhere(test)
}

// Default cast fixtures use the same counted runtime and table as ordinary fixtures, each in its own committed count
// file.
func interfaceCastCountCases() []countCase {
	var cases []countCase
	for _, name := range []string{"visitor", "wrong-kind"} {
		path := interfaceFixturePath(name)
		cases = append(
			cases,
			countCase{path, func(test *testing.T) (string, func() string) { return interfaceCastCounted(test, path) }},
		)
	}
	var paths []string
	for _, name := range []string{
		"default-staged",
		"default-wrong-type",
		"default-wrong-boolean",
		"default-literal",
		"default-boxed-string",
		"default-boxed-write",
		"default-destructure",
		"default-read-before-set",
	} {
		paths = append(paths, interfaceFixturePath(name))
	}
	// These rows count the source lowering and shared readiness helpers. The checked
	// view substitution in TestNarrowedFieldUsesSharedReadiness is a separate IR probe.
	for _, name := range []string{"identifier", "identifier-uninitialized", "number", "number-uninitialized"} {
		paths = append(paths, "go/tests/typescript/interface_downcasts/readiness-"+name+".ts")
	}
	for _, name := range []string{
		"interfaces-good",
		"interfaces-missing-inherited",
		"interfaces-uninitialized-object",
		"interfaces-wrong-inherited",
		"objects-good",
		"objects-missing-nested",
		"objects-uninitialized-nested",
		"objects-untagged-good",
		"objects-untagged-wrong",
		"objects-wrong-nested",
		"optional-read-control",
		"flag-downcast-wrong",
	} {
		paths = append(paths, interfaceFixturePath("lane1/"+name))
	}
	for _, path := range paths {
		cases = append(cases, countCase{
			path,
			func(test *testing.T) (string, func() string) { return counted(test, path, false, nil, false, false) },
		})
	}
	return cases
}

// interfaceCastCounted is a cast fixture compiled by the stage 0 compiler's default, the C its row runs, and measure,
// which builds that C counted, runs it and returns the row, as its shard's product does (countRows).
func interfaceCastCounted(test *testing.T, path string) (string, func() string) {
	test.Helper()
	// The stage 0 compiler is a product built ahead, run here as go run ran it (#5qykzj5): its owner builds it
	// (build_cache.AdamicOwner), so a count product measuring this row finds it rather than building it again.
	command := exec.Command(build_cache.AdamicBuiltElsewhere(test), "c", path)
	command.Dir = repository

	source, outputError := command.Output()
	if outputError != nil {
		test.Fatalf("default compiler for %s: %v", path, outputError)
	}
	// wrong-kind.ts's cast fails, as it's meant to, with its counts written as it stops.
	exit := 0
	if strings.HasSuffix(path, "wrong-kind.ts") {
		exit = 70
	}
	row := count_products.Row{Key: path, C: string(source), Run: count_products.Plain, Checked: true, Exit: exit}
	countRows.Store(path, row)
	return countPortable(test, string(source), ""), func() string { return countMeasuredHere(test, row) }
}
