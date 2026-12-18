package worker

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/internal/worker/test_tools"
)

// Each package declares the same input-keyed tool product; no TestMain build.
func jsonTypes(test testing.TB) string {
	test.Helper()
	// Reads: go/tests/oracle/node/json_types.go
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs(
		"",
		"json-types",
		"./go/tests/oracle/node/json_types.go",
		nil,
		nil,
	)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	return filepath.Join(findWorkerProduct(test, inputs), "json-types")
}
func TestProduct_WorkerJsonTypes(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/oracle/node/json_types.go
	build_cache.GoBuild(test, "json-types", "./go/tests/oracle/node/json_types.go", nil)
}

func jsonTypesEnvironment(test testing.TB, path string) []string {
	test.Helper()
	source, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	if !strings.Contains(string(source), "decodeJson") && !strings.Contains(string(source), "encodeJson") {
		return nil
	}
	return []string{"ADAMIC_JSON_TYPES=" + jsonTypes(test)}
}

// TestMain selects the installed SDK; all build inputs remain TestProduct_ units. The test2json the mutant checks run
// goes with the run.
func TestMain(suite *testing.M) {
	test_tools.ConfigureWasi()
	code := suite.Run()
	if test2jsonDirectory != "" {
		// A directory that won't go changes no test's verdict, so it is named rather than failing the run.
		if removeError := os.RemoveAll(test2jsonDirectory); removeError != nil {
			log.Printf("worker: the mutant checks' test2json stays behind: %v", removeError)
		}
	}
	os.Exit(code)
}
