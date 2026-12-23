package split_test

import (
	"os"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
)

// Each package declares the same input-keyed tool product; no TestMain build.
func jsonTypes(test testing.TB) string {
	test.Helper()
	// Reads: go/tests/oracle/node/json_types.go
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	return build_cache.GoBuild(test, "json-types", "./go/tests/oracle/node/json_types.go", nil)
}
func TestProduct_JsonTypes(test *testing.T) { test.Parallel(); jsonTypes(test) }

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
