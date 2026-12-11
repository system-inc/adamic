package oracle

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/tests/oracle/count_products"
)

func init() {
	for _, name := range []string{"paths.a", "errors.a", "closure.a", "nul.a", "walk-paths.a", "walk-errors.a"} {
		key := "go/tests/oracle/testdata/host_realpath/" + name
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
				// The filesystem, working directory and environment it runs in are count_products' (its realpath
				// layout, as realpathDirectory lays one out), which key its shard's product with count_products' files;
				// temporary directory spelling changes no value count. It must finish.
				row := count_products.Row{Key: key, C: source, Run: count_products.Realpath, Checked: true}
				countRows.Store(key, row)
				return countPortable(test, source, path) +
					"\nrealpath", func() string { return countMeasuredHere(test, row) }
			}},
		)
	}
}
