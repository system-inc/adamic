package native_test

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// jsonTypes is go/tests/oracle/node/json_types.go built as a product, keyed by everything it compiles: the tool
// node.mjs runs to give a program that decodes or encodes JSON its type descriptors. Without ADAMIC_JSON_TYPES naming
// it, node.mjs would go run the tool itself, and Loom's runners never build. Each package declares the same input-keyed
// product (go/tests/oracle, go/internal/split), so Workshop builds it once.
func jsonTypes(test testing.TB) string {
	test.Helper()
	return build_cache.GoBuild(test, "json-types", "./go/tests/oracle/node/json_types.go", nil)
}

// TestProduct_JsonTypes builds jsonTypes ahead, so no witness's run pays for it.
func TestProduct_JsonTypes(test *testing.T) {
	test.Parallel()
	jsonTypes(test)
}
