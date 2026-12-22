package oracle

import (
	"path/filepath"
	"testing"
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
