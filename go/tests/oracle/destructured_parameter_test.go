package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// destructuredParameterPrograms is how many programs destructured_parameter holds, each twice, as .a and as .ts.
const destructuredParameterPrograms = 24

// A parameter written as a pattern has no name to read as text, so asking whether it's the this parameter must not
// read one (#rvqfsw2). Each program under destructured_parameter is there as .a and as .ts. In most, a function with
// such a parameter is passed by its name: to map, to a program's own function, into a field and a variable, from
// inside another function, and from a namespace. The namespace programs, and a function that shares its name with a
// namespace, also reach the namespace checks, which ask the same of every parameter. A generator's pattern, and a
// pattern with a default for the whole parameter, stop where they're written. Each .stop file holds the stop whole,
// or "lowers", and a program that lowers is held to Node on release, sanitized native and JavaScript.
// go/compiler/lower/destructured-parameter.mutants.md has the mutant.
func TestDestructuredParameterPassedByName(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/destructured_parameter"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if extension := filepath.Ext(entry.Name()); extension != ".a" && extension != ".ts" {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, directory, entry.Name()))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			expected, readError := os.ReadFile(absolute + ".stop")
			if readError != nil {
				test.Fatal(readError)
			}
			program, loweredError := lowered(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" || loweredError != nil {
				if got := callerPartStop(loweredError); got != stop {
					test.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source on Node: exit %d stderr %q", truth.exitCode, truth.stderr)
			}
			sanitized, _ := natively(test, program)
			for _, backend := range []struct {
				name string
				got  run
			}{
				{"release", released(test, program)},
				{"sanitized", sanitized},
				{"JavaScript", onJavaScriptBackend(test, program)},
			} {
				if difference := disagreement(truth, backend.got); difference != "" {
					test.Fatalf("%s: %s: Node %q, got %q", backend.name, difference, truth.stdout, backend.got.stdout)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != destructuredParameterPrograms {
		test.Fatalf("found %d programs, want %d", programs, destructuredParameterPrograms)
	}
}
