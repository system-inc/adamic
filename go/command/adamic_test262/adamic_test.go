package main

import (
	"os"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// prepare is a subprocess engine over this checkout, running the shared stage 0 compiler product.
func prepare(test testing.TB, test262 string, work string) (*engine, error) {
	test.Helper()
	// Reads: go/compiler/lower/*.go
	return prepareMode("../../..", test262, work, productAdamic(test), nil, false)
}

// productAdamic links the shared stage 0 compiler (build_cache.Adamic) where an engine wants it, so no test's engine
// runs go build.
func productAdamic(test testing.TB) adamicBuilder {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	adamic := build_cache.Adamic(test)
	return func(output string) error { return os.Symlink(adamic, output) }
}

func TestProduct_Adamic(test *testing.T) {
	test.Parallel()
	build_cache.AdamicBuiltElsewhere(test)
}
