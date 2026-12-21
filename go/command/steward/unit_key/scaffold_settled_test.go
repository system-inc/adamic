package unit_key

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
)

// A scaffold for task #0g4eykb, never landed: each unit's settled packages at the tree SETTLED_ROOT names.
func TestScaffoldSettledPackages(test *testing.T) {
	root := os.Getenv("SETTLED_ROOT")
	if root == "" {
		test.Skip("SETTLED_ROOT names no tree")
	}
	read := func(name string) []byte {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if readError != nil {
			test.Fatal(readError)
		}
		return content
	}
	executors := read("go/command/steward/policy/executors.txt")
	compilers := read("go/command/steward/policy/compiler-dependencies.json")
	order := read(ProductOrderPath)
	keyer, openError := Open(root, closure.RunCommand, Policy{
		BaseExecutors: executors, CandidateExecutors: executors,
		BaseCompilerMap: compilers, CandidateCompilerMap: compilers,
		BaseProductOrder: order, CandidateProductOrder: order,
	})
	if openError != nil {
		test.Fatal(openError)
	}
	for _, importPath := range keyer.Packages() {
		directory, directoryError := keyer.directoryOf(importPath)
		if directoryError != nil {
			test.Fatal(directoryError)
		}
		settled := settledPackages(keyer.waits, directory, keyer.compilers[directory], keyer.directories)
		test.Logf("SETTLED %s %s", directory, strings.Join(settled, ","))
	}
}
