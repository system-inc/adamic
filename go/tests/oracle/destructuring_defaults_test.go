package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An object pattern's default lowers with JavaScript's meaning (#smqr4vn, lower's destructuredDefault):
// the field is read once, the default is evaluated only when that read is undefined, never for a
// present null, in source order, after the names before it, and the name holds its own type. Version.with's
// shape from tsc's semver.ts:124, a default with an effect, a default reading an earlier name, a let
// pattern and a destructured parameter each agree with Node natively, sanitized and on
// JavaScript. Union fields containing null and unknown are held to Node by
// TestDestructureUnionAgrees. The eager-default mutant is documented in
// go/compiler/lower/destructuring-defaults.mutants.md.
func TestDestructuringDefaultsAgree(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/destructuring_defaults"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".a") {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			loomViewsDAgrees(test, directory+"/"+entry.Name())
		})
	}
	if programs != 5 {
		test.Fatalf(
			"%d programs in %s, want 5: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}
