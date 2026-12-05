package fuzz

import (
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

func TestProduct_Adamic(test *testing.T) {
	test.Parallel()
	build_cache.AdamicBuiltElsewhere(test)
}
