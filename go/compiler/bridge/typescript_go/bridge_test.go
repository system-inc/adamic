package typescript_go_test

import (
	"path/filepath"
	"testing"

	"context"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
)

func firstDifference(left, right []byte) int {
	for index := 0; index < len(left) && index < len(right); index++ {
		if left[index] != right[index] {
			return index
		}
	}
	return min(len(left), len(right))
}

func TestTsGoRequiresLink(test *testing.T) {
	test.Parallel()
	fixture := filepath.Join("testdata", "queries.a")
	loaded, loadError := load.Load([]string{fixture})
	if loadError != nil {
		test.Fatal(loadError)
	}
	if _, lowerError := lower.Lower(context.Background(), loaded); lowerError == nil {
		test.Fatal("lowering accepted an unlinked checker call")
	}
	loaded.EnableTsGo()
	lowered, lowerError := lower.Lower(context.Background(), loaded)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	if !native.UsesTsGo(lowered) {
		test.Fatal("opted-in bridge calls lost")
	}
}
