// Package host_configuration selects the Node build recorded by a host fixture.
package host_configuration

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

//go:embed configurations.json
var registry embed.FS

type Configuration struct {
	Name      string `json:"name"`
	Node      string `json:"node"`
	Configure string `json:"configure"`
	Ruling    string `json:"ruling"`
}

// Resolve never falls back to stock Node for a configured row. Metadata readers
// use it too: a missing recipe is a visible skip, an unknown recipe is an error.
func Resolve(
	row int,
	configuration *Configuration,
	getenv func(string) string,
) (binary, skip string, resolveError error) {
	if configuration == nil {
		return "node", "", nil
	}
	data, readFileError := registry.ReadFile("configurations.json")
	if readFileError != nil {
		return "", "", readFileError
	}
	var known map[string]struct{ Node, Configure, Ruling, Environment, Probe, Expect string }
	if decodeError := json.Unmarshal(data, &known); decodeError != nil {
		return "", "", decodeError
	}
	spec, ok := known[configuration.Name]
	if !ok {
		return "", "", fmt.Errorf("row %d: unknown host configuration %q", row, configuration.Name)
	}
	if configuration.Node != spec.Node ||
		configuration.Configure != spec.Configure ||
		configuration.Ruling != spec.Ruling {
		return "", "", fmt.Errorf("row %d: invalid metadata for host configuration %s", row, configuration.Name)
	}
	binary = getenv(spec.Environment)
	if binary == "" {
		skip = fmt.Sprintf("row %d needs %s; set %s", row, configuration.Name, spec.Environment)
	} else if probeError := probe(binary, spec.Probe, spec.Expect); probeError != nil {
		return "", "", fmt.Errorf("row %d: %w", row, probeError)
	}
	return binary, skip, nil
}

// Both successful and failed probes are memoized, once per binary/recipe in a process.
var probes sync.Map

type probeResult struct {
	once       sync.Once
	probeError error
}

func probe(binary, expression, expected string) error {
	key := struct{ binary, expression, expected string }{binary, expression, expected}
	entry, _ := probes.LoadOrStore(key, &probeResult{})
	result, isProbeResult := entry.(*probeResult)
	if !isProbeResult {
		// Invariant: probes holds only the *probeResult this function stores.
		panic(fmt.Sprintf("host_configuration: probes holds a %T", entry))
	}
	result.once.Do(func() {
		timeoutContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		output, combinedOutputError := exec.CommandContext(timeoutContext, binary, "-p", expression).CombinedOutput()
		actual := strings.TrimSuffix(string(output), "\n")
		switch {
		case combinedOutputError != nil:
			result.probeError = fmt.Errorf(
				"configuration probe %q printed %q; expected %q (execution: %w)",
				binary,
				actual,
				expected,
				combinedOutputError,
			)
		case actual != expected:
			result.probeError = fmt.Errorf(
				"configuration probe %q printed %q; expected %q (execution: <nil>)",
				binary,
				actual,
				expected,
			)
		}
	})
	return result.probeError
}

// Skip returns a reason only for a valid configuration whose binary is missing.
// Errors return no skip: callers must continue to Require, which fails loudly.
// Each caller owns its t.Skip in a test file so the census can classify its test.
func Skip(row int, configuration *Configuration) string {
	_, why, resolveError := Resolve(row, configuration, os.Getenv)
	if resolveError != nil {
		return ""
	}
	return why
}

// Require resolves and verifies a binary without skipping. Callers first use
// Skip to classify an unavailable build at their own test's skip site.
func Require(test testing.TB, row int, configuration *Configuration) string {
	test.Helper()
	binary, skip, resolveError := Resolve(row, configuration, os.Getenv)
	if resolveError != nil {
		test.Fatal(resolveError)
	}
	if skip != "" {
		test.Fatal(skip)
	}
	return binary
}
