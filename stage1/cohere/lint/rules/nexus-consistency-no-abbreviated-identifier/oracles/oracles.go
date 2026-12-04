// Package oracles owns the live typed reference for the contextual-key gap.
package oracles

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

var producer bool

func TypedOwnership(test *testing.T, repository string) string {
	test.Helper()
	return typedOwnership(test, repository)
}

func typedOwnership(test *testing.T, repository string) string {
	test.Helper()
	source := filepath.Join(
		repository,
		"stage1/cohere/lint/rules/nexus-consistency-no-abbreviated-identifier/testdata/contextual_key_oracle.go",
	)
	virtual := filepath.Join(repository, "cohere/adamic_abbreviated_typed_ownership/main.go")
	data, encodeError := json.Marshal(map[string]any{"Replace": map[string]string{virtual: source}})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	overlay := filepath.Join(test.TempDir(), "overlay.json")
	if writeError := os.WriteFile(overlay, data, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	arguments := []string{"-overlay=" + overlay}
	const output = "typed-ownership-oracle"
	if producer {
		return build_cache.GoBuildIn(test, "cohere", output, virtual, arguments)
	}
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs("cohere", output, virtual, arguments, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	directory := build_cache.BuiltElsewhere(test, "typed ownership oracle", inputs,
		"stage1/cohere/lint/rules/nexus-consistency-no-abbreviated-identifier/oracles TestProduct_TypedOwnership",
		func(string) error { return fmt.Errorf("settle the typed ownership oracle owner first") })
	return filepath.Join(directory, output)
}
