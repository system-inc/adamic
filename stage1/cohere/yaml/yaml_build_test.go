package yaml

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// yamlBuild is entries of this package (paths relative to it) lowered together, and compiled with options.
type yamlBuild struct {
	name    string
	entries []string
	options native_runtime.Options
}

// lowered is the product holding <stem>.c and <stem>.mjs for every entry.
func (build yamlBuild) lowered(test *testing.T) string {
	test.Helper()
	recipe := "lower+native.C+javascript.JavaScript " + strings.Join(build.entries, " ")
	return yamlProduct(test, "lowered "+build.name+" "+recipe, func() string {
		inputs := yamlPortInputs(test, "yaml-"+build.name+"-lowered")
		inputs.Flags = append(inputs.Flags, recipe)
		return build_cache.Product(test, inputs, func(directory string) error {
			for _, entry := range build.entries {
				if yamlLowerError := yamlLower(directory, entry); yamlLowerError != nil {
					return yamlLowerError
				}
			}
			return nil
		})
	})
}

// native is the product holding the binary <stem> for every entry, compiled from lowered's C with build.options.
func (build yamlBuild) native(test *testing.T) string {
	test.Helper()
	recipe := "lower+native.C+javascript.JavaScript " + strings.Join(build.entries, " ")
	// Build branches on options Flags doesn't spell, Split and Request among them, so the options are keyed whole.
	flags := append(native_runtime.Flags(build.options), fmt.Sprintf("options=%+v", build.options))
	return yamlProduct(test, "native "+build.name+" "+recipe+" "+strings.Join(flags, " "), func() string {
		lowered := build.lowered(test)
		inputs := yamlPortInputs(test, "yaml-"+build.name+"-native")
		inputs.Flags = append(inputs.Flags, recipe)
		inputs.Flags = append(inputs.Flags, flags...)
		inputs.Flags = append(inputs.Flags, "ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"))
		inputs.Toolchain = append(inputs.Toolchain, build_cache.CompilerReport("clang"))
		return build_cache.Product(test, inputs, func(directory string) error {
			for _, entry := range build.entries {
				source, readError := os.ReadFile(filepath.Join(lowered, yamlStem(entry)+".c"))
				if readError != nil {
					return readError
				}
				if buildError := native.Build(
					string(source),
					filepath.Join(directory, yamlStem(entry)),
					build.options,
				); buildError != nil {
					return fmt.Errorf("%s: %w", entry, buildError)
				}
			}
			return nil
		})
	})
}

// binary is entry's native binary.
func (build yamlBuild) binary(test *testing.T, entry string) string {
	test.Helper()
	return filepath.Join(build.native(test), yamlStem(entry))
}

// emitted is entry's emitted JavaScript.
func (build yamlBuild) emitted(test *testing.T, entry string) string {
	test.Helper()
	return filepath.Join(build.lowered(test), yamlStem(entry)+".mjs")
}
