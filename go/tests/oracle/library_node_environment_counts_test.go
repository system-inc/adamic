package oracle

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/tests/oracle/count_products"
)

func processEnvironmentFixtureEnvironment(name string) []string {
	if name == "nul.a" {
		return []string{"A=set", "ADAMIC_ENV_NUL_CODE=0"}
	}
	if name == "prototype.a" {
		return []string{"toString=own environment string"}
	}
	return []string{"ADAMIC_ENV_READ_SET=set", "ADAMIC_ENV_READ_EMPTY=", "ADAMIC_ENV_READ_UNICODE=héllo 世界 🌍"}
}

func init() {
	for _, name := range []string{
		"reads.a",
		"prototype.a",
		"nul.a",
		"mutations.a",
		"mutation_values.a",
		"mutation_special_names.a",
	} {
		key := "go/tests/oracle/testdata/process_env/" + name
		additionalFixtureCounts = append(
			additionalFixtureCounts,
			countCase{key, func(test *testing.T) (string, func() string) {
				path, absolutePathError := filepath.Abs(filepath.Join(repository, key))
				if absolutePathError != nil {
					test.Fatal(absolutePathError)
				}
				loaded, loadDisplayedError := load.LoadDisplayed([]string{path}, func(file string) string {
					if file == path {
						return "<source>.a"
					}
					return countPortable(test, file, "")
				})
				if loadDisplayedError != nil {
					test.Fatal(loadDisplayedError)
				}
				program, lowerError := lower.Lower(context.Background(), loaded)
				if lowerError != nil {
					test.Fatal(lowerError)
				}
				source := native.C(program)
				environment := processEnvironmentFixtureEnvironment(name)
				// Environment bytes are inputs to the measurement, never inherited state.
				runs := countPortable(test, source, path) + "\nenvironment " + strings.Join(environment, "\n")
				// It runs with exactly these variables, as processEnvironmentRun runs it, and must finish.
				row := count_products.Row{
					Key:       key,
					C:         source,
					Run:       count_products.Environment,
					Variables: environment,
					Checked:   true,
				}
				countRows.Store(key, row)
				return runs, func() string { return countMeasuredHere(test, row) }
			}},
		)
	}
}
