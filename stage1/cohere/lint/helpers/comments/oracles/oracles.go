// Package oracles owns the compiler-free Go oracle products for this port.
package oracles

import (
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	"os"
	"path/filepath"
	"testing"
)

var producer bool

func Comments(test *testing.T) string {
	test.Helper()
	root, rootPathError := filepath.Abs("../../../../../cohere")
	if rootPathError != nil {
		test.Fatal(rootPathError)
	}
	main, mainPathError := filepath.Abs("testdata/oracle.go")
	if mainPathError != nil {
		test.Fatal(mainPathError)
	}
	exports, exportsPathError := filepath.Abs("testdata/exports.go")
	if exportsPathError != nil {
		test.Fatal(exportsPathError)
	}
	virtual := filepath.Join(root, "adamic_comments_oracle.go")
	overlay, encodeError := json.Marshal(map[string]any{"Replace": map[string]string{
		virtual: main,
		filepath.Join(root, "internal/typescript_language/ecmascript/comments/adamic_exports.go"): exports,
	}})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	path := filepath.Join(test.TempDir(), "overlay.json")
	if writeError := os.WriteFile(path, overlay, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	// Cohere with the oracle laid over it is a product built ahead, keyed through the overlay (#5qykzj5).
	return stock(test, "go-oracle-owner-v1", virtual, []string{"-overlay=" + path})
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
		"stage1/cohere/lint/helpers/comments/oracles owners",
		func(string) error { return fmt.Errorf("settle the oracle owner first") },
	)
	return filepath.Join(directory, output)
}
