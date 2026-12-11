package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A call through ?. to a Node host method stops unless the method's own host lowering guards an
// optional receiver, read from lower's optionalHostCallGuarded (#3625x53). n1 (Dirent), n2 (Stats)
// and n3 (Stats | Dirent | undefined) now guard their predicates through optionalIntrinsic's mark.
// Each runs on undefined and present receivers against Node on release, sanitized native and
// JavaScript; n3 presents both Stats and Dirent. These are the table's guarded-host pins.
// n4 calls process's cwd through ?. on a local NodeJS.Process | undefined: nodeHost lowers cwd
// to host_cwd without reading the receiver, but handing process to the local is a namespace object
// used as a value, which stops first. The cwd road there remains unreached; the rule closes it if
// that stop lifts. process?.cwd() on the process binding stops at the rule too, since a member's
// name can't tell its proven receiver from a local. n5 is entry?.isFile?.() on Dirent | undefined:
// optionalMethodCall leaves it to optionalCall's optional-function-call stop before this rule.
// n6 reaches the unguarded cwd road through a parameter handed only undefined, without handing
// the process namespace over as a value. It stops here; either removing the rule or admitting
// node:process.Process.cwd in the table makes it print present where Node prints undefined.
// p1, a method the program declares, called on undefined and present receivers, still lowers and
// agrees with Node. Each program's whole stop is pinned in its .stop file, or "lowers". The two
// mutants are recorded in go/compiler/lower/optional-host-call.mutants.md and caught by n6's pair.
func TestOptionalHostCalls(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/optional_host_call"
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
			path := filepath.Join(directory, entry.Name())
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			expected, readError := os.ReadFile(absolute + ".stop")
			if readError != nil {
				test.Fatal(readError)
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source Node: exit %d stderr %q", truth.exitCode, truth.stderr)
			}
			program, loweredError := lowered(test, absolute)
			if stop := strings.TrimSpace(string(expected)); stop != "lowers" {
				if loweredError == nil {
					test.Fatalf("lowered, want %q", stop)
				}
				if got := strings.ReplaceAll(
					loweredError.Error(),
					strings.TrimSuffix(absolute, path),
					"",
				); got != stop {
					test.Fatalf("stop: got %q, want %q", got, stop)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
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
					test.Fatalf(
						"%s: %s: Node %q, %s %q",
						backend.name,
						difference,
						truth.stdout,
						backend.name,
						backend.got.stdout,
					)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != 14 {
		test.Fatalf("found %d programs, want 14", programs)
	}
}
