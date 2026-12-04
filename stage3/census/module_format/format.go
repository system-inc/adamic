// Package module_format declares the bundle format used by tsc measurements.
// It has no compiler dependency, so scratch lower overlays can share the input.
package module_format

import (
	"fmt"
	"os"
)

// parse reads CENSUS_MODULE_FORMAT, an empty value meaning CommonJSBundle, and returns the declared format's name or
// the error naming an unknown value.
func parse() (string, error) {
	value := os.Getenv("CENSUS_MODULE_FORMAT")
	switch value {
	case "", "CommonJSBundle":
		return "CommonJSBundle", nil
	case "EcmaScript":
		return value, nil
	default:
		return "", fmt.Errorf("invalid CENSUS_MODULE_FORMAT %q: want CommonJSBundle or EcmaScript", value)
	}
}

// Check returns the error for an unknown CENSUS_MODULE_FORMAT and nil for a declared one. Each program that reads the
// format calls it at its start and exits with the error, so Name and Resolve only ever see a declared value.
func Check() error {
	_, parseError := parse()
	return parseError
}

// Name returns the declared format's name.
func Name() string {
	name, parseError := parse()
	if parseError == nil {
		return name
	}
	// Invariant: every program that reads the format calls Check at its start, so an unknown value never reaches here.
	panic(parseError)
}

// Resolve selects the compiler's declared constants without importing the compiler
// (the scratch lower overlay itself imports this package).
func Resolve[T ~string](commonJsBundle, ecmaScript T) T {
	if Name() == "EcmaScript" {
		return ecmaScript
	}
	return commonJsBundle
}
