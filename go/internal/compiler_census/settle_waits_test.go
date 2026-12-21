package compiler_census

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Map on a stand-in whose product order has the compilers' product tests waiting on oracle's, and oracle's on deep's:
// every package whose settle runs a compiler's product tests (a compiler itself, a consumer of the census) gains oracle
// and, through oracle's wait, deep; oracle's own entry gains deep; a package with no entry whose own product test waits
// on oracle gains an entry; a wait into a directory that is no package adds nothing; a package that settles no product
// test that waits outside it gains nothing. Mutant: the derivation dropped, and consumer loses oracle as a compiler.
// Mutant: the derivation run once, and a package an added package's settle reaches (deep, through oracle's own
// TestProduct_Far) is missed.
func TestTheMapAddsThePackagesASettleWaitsOn(test *testing.T) {
	test.Parallel()
	files := map[string]string{
		"go.mod":               "module example.com/standin\n\ngo 1.24\n",
		"consumer/consumer.go": "package consumer\n\nimport _ \"os/exec\"\n",
		"oracle/oracle.go":     "package oracle\n",
		"deep/deep.go":         "package deep\n",
		"far/far.go":           "package far\n",
		"solo/solo.go":         "package solo\n",
		"clean/clean.go":       "package clean\n",
		DeclarationsPath:       `{"version": 1}`,
		ProductOrderPath: `{
    "version": 1,
    "waits": {
        "go/compiler/lower TestProduct_Agreement": ["oracle TestProduct_Runtimes"],
        "oracle TestProduct_Runtimes": ["deep TestProduct_Source"],
        "oracle TestProduct_Far": ["far TestProduct_Corpus"],
        "solo TestProduct_Probe": ["oracle TestProduct_Runtimes", "missing TestProduct_Gone"],
        "clean TestProduct_Own": ["clean TestProduct_Other"]
    }
}
`,
	}
	for _, directory := range Compiler {
		files[directory+"/package.go"] = "package " + filepath.Base(directory) + "\n"
	}
	root := standIn(test, files)
	compilerMap, mapError := Map(root)
	if mapError != nil {
		test.Fatal(mapError)
	}
	compilerWithWaits := append(slices.Clone(Compiler), "deep", "far", "oracle")
	want := map[string][]string{
		"consumer": compilerWithWaits,
		"oracle":   {"deep", "far"},
		"solo":     {"deep", "far", "oracle"},
	}
	for _, directory := range Compiler {
		want[directory] = compilerWithWaits
	}
	for _, directory := range slices.Sorted(maps.Keys(unitedKeys(want, compilerMap.Packages))) {
		got, generated := compilerMap.Packages[directory]
		wanted, expected := want[directory]
		switch {
		case !expected:
			test.Errorf("%s is in the map, depending on %v, and shouldn't be", directory, got)
		case !generated:
			test.Errorf("%s is missing, want %v", directory, wanted)
		case !slices.Equal(got, wanted):
			test.Errorf("%s depends on %v, want %v", directory, got, wanted)
		}
	}
}

// A wait spelled other than `<package> TestProduct_<name>` refuses the map, as the settle refuses it, so a misspelling
// never reads as one wait fewer; a tree without a product order has no waits.
func TestTheSettleWaitsRefuseAWaitTheSettleWould(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		order   string
		refused string
	}{
		{order: `{"waits": {"a TestProduct_X": ["b TestProduct_Y"]}}`},
		{order: `{"waits": {"a TestProduct_X": ["b TestOther"]}}`, refused: `"b TestOther"`},
		{order: `{"waits": {"a TestX": []}}`, refused: `"a TestX"`},
		{order: `{"waits": {"a TestProduct_X": ["../b TestProduct_Y"]}}`, refused: `"../b TestProduct_Y"`},
		{order: `{"waits": [1]}`, refused: "cannot unmarshal"},
	} {
		root := test.TempDir()
		writeFiles(test, root, map[string]string{ProductOrderPath: row.order})
		_, waitsError := SettleWaits(root)
		switch {
		case row.refused == "" && waitsError != nil:
			test.Errorf("%s: refused, %v", row.order, waitsError)
		case row.refused != "" && (waitsError == nil || !strings.Contains(waitsError.Error(), row.refused)):
			test.Errorf("%s: %v, want a refusal naming %s", row.order, waitsError, row.refused)
		}
	}
	waits, waitsError := SettleWaits(test.TempDir())
	if waitsError != nil || len(waits) != 0 {
		test.Errorf("a tree with no product order has waits %v, %v, want none", waits, waitsError)
	}
}
