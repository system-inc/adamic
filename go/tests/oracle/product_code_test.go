package oracle

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native/runtime_products"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// repositoryRoot is the repository's root as an absolute path, where a product that holds another is keyed.
func repositoryRoot(test *testing.T) string {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return root
}

// holding is inputs holding the key of each product its build reads (build_cache.HoldingProducts).
func holding(test *testing.T, inputs build_cache.Inputs, read ...build_cache.Inputs) build_cache.Inputs {
	test.Helper()
	held, holdingError := build_cache.HoldingProducts(repositoryRoot(test), inputs, read...)
	if holdingError != nil {
		test.Fatal(holdingError)
	}
	return held
}

// linkedArchive keys the runtime archive a recipe's binary links: under options, for C that turns on features. A recipe
// holds that key (holding), and with it the C compiler, the archiver, the system headers and the flags its own C is
// compiled with. A recipe that compiles a changed runtime of its own under options holds it for those too.
func linkedArchive(test *testing.T, options native_runtime.Options, features []string) build_cache.Inputs {
	test.Helper()
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(options, features...)
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	return runtime_products.Inputs(request)
}

// turnsOnNamed fails a build whose C turns on other features than its recipe named, since it would link an archive
// whose key the recipe doesn't hold.
func turnsOnNamed(code string, named []string) error {
	if features := native_runtime.Features(code); !slices.Equal(features, named) {
		return fmt.Errorf("the C turns on %q and its recipe names %q: name what it turns on", features, named)
	}
	return nil
}

// loweringCode is the test code lowered runs in. A product that lowers a program through it declares it, since no
// compiler input holds the code of this package's tests and a landing finds a product by what it declares.
var loweringCode = []string{
	"go/tests/oracle/cache_test.go",
	"go/tests/oracle/oracle_test.go",
}

// nodeCode is what onNode runs a program with beside loweringCode: the code that names the program's JSON types, the
// tool that reads them and the runner's own files. A product whose build runs Node declares it too.
var nodeCode = []string{
	"go/tests/oracle/json_types_test.go",
	"go/tests/oracle/node/adamic.mjs",
	"go/tests/oracle/node/json_decode.mjs",
	"go/tests/oracle/node/json_encode.mjs",
	"go/tests/oracle/node/json_types.go",
	"go/tests/oracle/node/node.mjs",
}
