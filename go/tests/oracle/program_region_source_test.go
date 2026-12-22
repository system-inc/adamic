package oracle

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/internal/program_source"
)

func programRegionSource(test *testing.T) string {
	test.Helper()
	// Reads: adamic/language/source.json
	inputs, build := program_source.Request(test, "../../..")
	return build_cache.Product(test, inputs, build)
}
func TestProduct_ProgramTscSource(test *testing.T) { test.Parallel(); programRegionSource(test) }
