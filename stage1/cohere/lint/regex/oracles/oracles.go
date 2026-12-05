// Package oracles owns the compiler-free Go oracle products for this port.
package oracles

import (
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	"path/filepath"
	"testing"
)

var producer bool

func Program(test *testing.T, file, output string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(file)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return stock(test, output+"-owner-v1", path, nil)
}

// stock is the identical stock request in owners and finders; only the owner builds.
func stock(test testing.TB, output, packagePath string, arguments []string, environment ...string) string {
	test.Helper()
	if producer {
		return build_cache.GoBuildIn(test, "cohere", output, packagePath, arguments, environment...)
	}
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs(
		"cohere",
		output,
		packagePath,
		arguments,
		nil,
		environment...,
	)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	directory := build_cache.BuiltElsewhere(
		test,
		"Go oracle",
		inputs,
		"stage1/cohere/lint/regex/oracles owners",
		func(string) error { return fmt.Errorf("settle the oracle owner first") },
	)
	return filepath.Join(directory, output)
}
