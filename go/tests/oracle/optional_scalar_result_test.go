package oracle

import (
	"os"
	"path/filepath"
	"testing"
)

// optionalScalarResultPrograms are TestOptionalScalarResults' programs, counted rows of their own, since
// they're .ts, outside the oracle's fixtures.
var optionalScalarResultPrograms = []string{
	"array_local.ts",
	"map_value.ts",
	"record_graph.ts",
	"record_missing.ts",
	"string_receiver.ts",
}

func init() {
	for _, name := range optionalScalarResultPrograms {
		path := "go/tests/oracle/testdata/optional_scalar_result/" + name
		additionalFixtureCounts = append(additionalFixtureCounts, countCase{
			path,
			func(test *testing.T) (string, func() string) { return counted(test, path, false, nil, false, false) },
		})
	}
}

// A library call through ?. whose result is a number or a boolean holds that result as a maybe,
// since optionalIntrinsic tests the receiver whatever its type says: a record's value read can be
// missing where the type holds none (#qgthc6g, Language's find on #t5q4prw). Held as the scalar the
// checker types it, the absent arm was undefined in a double, C clang refused, and in a boolean it
// read false where Node reads undefined. record_graph.ts is Language's shape in a graph program,
// its record holding strings, since a record holding the graph's nodes is #t5q4prw's road, and
// record_missing.ts reads keys the record lacks, each call there undefined on Node. The rest are
// receivers the checker proves present: a local array, a string and a Map's asserted value. Each
// runs against Node natively, sanitized with the leak check, on the JavaScript backend and by the
// counted build.
// Ruling: Adamic.md#narrowing.narrowed-record-optional-operand.
func TestOptionalScalarResults(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/optional_scalar_result"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if extension := filepath.Ext(entry.Name()); extension != ".a" && extension != ".ts" {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			graphOracleWitness(test, filepath.Join(directory, entry.Name()))
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != len(optionalScalarResultPrograms) {
		test.Fatalf(
			"%d programs in %s, want the %d optionalScalarResultPrograms counts",
			programs,
			directory,
			len(optionalScalarResultPrograms),
		)
	}
}
