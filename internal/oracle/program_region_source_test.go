package oracle

import (
	"testing"

	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/program_source"
)

func programRegionSource(test *testing.T) string {
	test.Helper()
	inputs, build := program_source.Request(test, "../..")
	return buildcache.Product(test, inputs, build)
}
func TestProduct_ProgramTscSource(test *testing.T) { test.Parallel(); programRegionSource(test) }
