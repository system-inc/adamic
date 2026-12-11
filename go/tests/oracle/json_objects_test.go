package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// JSON.stringify of an object reference (#d9ep7de) prints the allocation, through json_objects.c's provider:
// its own names in Node's order and each slot by the representation byte its last write left, never by the
// declared type. Each fixture is held to Node on native sanitized and released, the JavaScript backend, wasm32
// and the counted build. Mutants: walking the shape's names in declaration order instead of
// adamic_object_ordered reds view_order (its index key comes first on Node); reading every null pointer as null
// reds nullish (its undefined fields print null); and reading a null pointer in a String slot as null reds
// nullish too (a string | undefined a variable wrote, as in { name: maybeName }, prints "name":null).
// Function fields are omitted and function array entries print null; nonfinite fields print null; decoded
// allocations print their fields even through a class field (#pmjwn79). Treating a closure as an empty
// object in json_stringify.c instead of a function reds functions.
// Dropping the nullable write branch reds null_variable/0; writing the null tag for both cases reds
// undefined_variable/0. Dropping the logical assignment byte update reds logical_and_null/0.
// Leaving the decoder's first slot without its representation byte in json_decode.c reds decoded/0,
// decoded/1 and decoded/4 (an implementation word).
var jsonObjectsFixtures = []string{
	"literal",
	"class",
	"nested",
	"optional",
	"view_order",
	"hidden",
	"nullish",
	"functions",
	"nonfinite",
	"decoded",
	"null_variable",
	"undefined_variable",
	"logical_and_null",
	"logical_coalesce_undefined",
}

func TestJsonObjectsAgreeWithNode(test *testing.T) {
	test.Parallel()
	for _, name := range jsonObjectsFixtures {
		for backend := 0; backend < 5; backend++ {
			test.Run(name+"/"+strconv.Itoa(backend), func(test *testing.T) {
				test.Parallel()
				fixtureAgreesOnBackend(test, "go/tests/oracle/testdata/json_objects_"+name+".a", backend)
			})
		}
	}
}

// What JSON.stringify of an object reference can reach and cannot print as Node does
// stops before lowering: toJSON members, library values, a class itself, a weak
// link and a graph type. Nullable reference writes carry their own semantic tags.
// Asking only the leaf class's own members for toJSON lowers to_json_inherited.a.
func TestJsonObjectsRefused(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/json_objects_refused"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".a") {
			continue
		}
		programs++
		path := directory + "/" + name
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, absolute)
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) {
				test.Fatalf("want NotYet, got %v", loweredError)
			}
			expected, readError := os.ReadFile(strings.TrimSuffix(absolute, ".a") + ".refused")
			if readError != nil {
				test.Fatal(readError)
			}
			got := strings.ReplaceAll(notYet.Error(), strings.TrimSuffix(absolute, path), "")
			if got != strings.TrimSpace(string(expected)) {
				test.Fatalf("diagnostic: got %q, want %q", got, strings.TrimSpace(string(expected)))
			}
		})
	}
	if programs != 9 {
		test.Fatalf(
			"%d programs in %s, want 9: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}
