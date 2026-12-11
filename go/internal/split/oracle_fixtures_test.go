package split_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

func compilingOracleFixtures(test *testing.T) []string {
	test.Helper()
	inputs, goTestInputsError := build_cache.GoTestInputs("", "oracle.test", "./go/tests/oracle", nil, nil)
	if goTestInputsError != nil {
		test.Fatal(goTestInputsError)
	}
	inputs.Name = "oracle compiling fixtures"
	directory := build_cache.BuiltElsewhere(test, "oracle's compiling fixture registry", inputs,
		"go/tests/oracle TestProduct_OracleCompilingFixtures", func(string) error {
			return fmt.Errorf("run go/tests/oracle TestProduct_OracleCompilingFixtures ahead")
		})
	data, readError := os.ReadFile(filepath.Join(directory, "fixtures.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var paths []string
	if decodeError := json.Unmarshal(data, &paths); decodeError != nil {
		test.Fatal(decodeError)
	}
	var selected []string
	for _, path := range paths {
		// Keep the snapshot family's original corpus directory. Supporting modules
		// and unregistered review witnesses aren't compiling oracle entry points.
		// A .ts entry is a program as an .a is, its downcasts checked rather than proven.
		if strings.HasPrefix(path, "go/tests/oracle/testdata/") &&
			(filepath.Ext(path) == ".a" || filepath.Ext(path) == ".ts") {
			selected = append(
				selected,
				filepath.Join("../../tests/oracle/testdata", strings.TrimPrefix(path, "go/tests/oracle/testdata/")),
			)
		}
	}
	if len(selected) == 0 {
		test.Fatal("oracle registered no compiling .a or .ts fixtures")
	}
	return selected
}

func TestProduct_SplitOracleFixtures(test *testing.T) { test.Parallel(); compilingOracleFixtures(test) }
