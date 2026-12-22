package fuzz

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

func TestProduct_Adamic(test *testing.T) {
	test.Parallel()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	build_cache.AdamicBuiltElsewhere(test)
}
