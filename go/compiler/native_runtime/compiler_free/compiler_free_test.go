// Package compiler_free holds the guard that go/compiler/native_runtime imports no package of the compiler, so a
// runtime archive's key, which holds the runtime's import closure, never moves with the compiler (#tb722h2 H2). It sits
// apart from package native_runtime, so its test is in no runtime archive's key, as source_paths' is.
package compiler_free

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// compilerPackages are the compiler's packages the runtime may never import, each with every package under it.
// go/compiler/native_runtime isn't under go/compiler/native: a package path is under another only past a slash.
var compilerPackages = []string{
	"github.com/system-inc/adamic/go/compiler/native",
	"github.com/system-inc/adamic/go/compiler/ir",
	"github.com/system-inc/adamic/go/internal/flow",
	"github.com/system-inc/adamic/go/compiler/lower",
	"github.com/system-inc/adamic/go/compiler/javascript",
}

// go/compiler/native_runtime, its own files without its tests, imports no package of the compiler, directly or through
// another: go list's dependencies of it name none of compilerPackages, nor any package under one. The archive's build
// moved here from go/compiler/native so its key would hold toolchain, build_cache/location and the runtime alone, and
// one import of the compiler would put every compiler edit back in the key of every archive. Mutant
// (compiler_free.mutant.md): a blank import of go/compiler/ir in options.go, which this names.
func TestTheRuntimeImportsNoCompilerPackage(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	listed, outputError := toolchain.CommandIn(
		root,
		"go",
		"list",
		"-deps",
		"-f",
		"{{.ImportPath}}",
		"./go/compiler/native_runtime",
	).Output()
	if outputError != nil {
		test.Fatalf("go list -deps ./go/compiler/native_runtime: %v", outputError)
	}
	dependencies := strings.Fields(string(listed))
	if !slices.Contains(dependencies, "github.com/system-inc/adamic/go/compiler/native_runtime") {
		test.Fatalf(
			"go list's dependencies of go/compiler/native_runtime don't hold it, so they aren't its: %q",
			dependencies,
		)
	}
	var found []string
	for _, dependency := range dependencies {
		for _, compiler := range compilerPackages {
			if dependency == compiler || strings.HasPrefix(dependency, compiler+"/") {
				found = append(found, dependency)
			}
		}
	}
	if len(found) > 0 {
		test.Fatalf(
			"go/compiler/native_runtime imports the compiler, so every compiler edit moves every runtime archive's key: %s",
			strings.Join(found, ", "),
		)
	}
}
