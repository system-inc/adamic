package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A spread runs its source's getters natively (runtime/object.c's adamic_object_copy_checked), so
// native/reuse.go's reachesGlobal and worker/purity.go judge an object literal by the getters
// lowering says its spread may run (ir.ObjectLiteral's SpreadGetters), a set read off the accessor
// registry, every registered class's getters whose instances are assignable to the type the spread
// sees, never a test of the source's type (Memory's and Compiler's ruling on #qk8rztp S2c-2b). Each
// program in testdata/reuse_spread agrees with Node natively, sanitized and on the JavaScript
// backend, and leaks nothing: a getter that writes the global a call was handed, an object literal's
// own (which a spread runs), a class's and one inherited from a base (which it doesn't, the set
// over-approximating), and the control without a getter. Each reads the copy by its named fields. The class's
// and the inherited one are .ts, since in .a a spread whose type declares as a field a member a class reaching it
// holds on its prototype is refused (spread_prototype_members.go, #vjvcnnj). The three literal_getter rows see the
// literal through a view narrower than its own type, which a fresh literal fails by excess properties, so
// spreadGetters relates it by relatedShape (#z6h9s7k): related raw, each was a heap use after free natively under
// ASan. This rule doesn't refuse them, since they hold no class.
// Mutants (h3-proof.sh, and testdata/iterable_views' mutants.md): the spread's case dropped from
// reachesGlobal, and spreadGetters' call made nil; each lets reuse lend or move the global across
// the getter's write, which only the object literal's row runs.
func TestReuseSpreadAgreesWithNode(test *testing.T) {
	test.Parallel()
	directory := "internal/oracle/testdata/reuse_spread"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".a") && !strings.HasSuffix(entry.Name(), ".ts") {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			// generatorAgrees holds any program to Node on every backend and to leaking nothing.
			generatorAgrees(test, directory+"/"+entry.Name())
		})
	}
	if programs != 7 {
		test.Fatalf(
			"%d programs in %s, want 7: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}
