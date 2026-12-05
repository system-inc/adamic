package fixtures

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the directory oracle itself against isolated status inputs, retaining
// the real tsc source, recorded Node result, and compiler invocation.
func TestHostStatusMutants(test *testing.T) {
	test.Parallel()
	data, readError := os.ReadFile("host/status.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var rows []fixture
	if decodeError := json.Unmarshal(data, &rows); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(rows) != 25 {
		test.Fatalf("got %d host fixtures, want 25", len(rows))
	}
	executable, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	repository, absolutePathError := filepath.Abs("../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, index := range []int{0, 15, 17} {
		for _, mutation := range []string{"real", "wrong stage", "missing fixture"} {
			test.Run(rows[index].File+"/"+mutation, func(test *testing.T) {
				test.Parallel()
				root := test.TempDir()
				directory := filepath.Join(root, "host")
				if createDirectoryError := os.Mkdir(directory, 0o700); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
				row := rows[index]
				source, readError := os.ReadFile(filepath.Join("host", row.File))
				if readError != nil {
					test.Fatal(readError)
				}
				if writeError := os.WriteFile(filepath.Join(directory, row.File), source, 0o600); writeError != nil {
					test.Fatal(writeError)
				}
				switch mutation {
				case "wrong stage":
					row.Stage0 = stage0{Outcome: "Checker", What: "planted incorrect stage"}
				case "missing fixture":
					row.File = "missing-host-status-mutant.a"
				}
				encoded, encodeError := json.Marshal([]fixture{row})
				if encodeError != nil {
					test.Fatal(encodeError)
				}
				if writeError := os.WriteFile(
					filepath.Join(directory, "status.json"),
					encoded,
					0o600,
				); writeError != nil {
					test.Fatal(writeError)
				}
				arguments := []string{"-test.run=^TestFixturesHost$", "-test.count=1", "-fixtures=" + root}
				arguments = append(arguments, childTestTimeout(test)...)
				result := execute(test, filepath.Join(repository, "stage3/fixtures"), nil, executable, arguments...)
				if mutation == "real" {
					if result.Exit != 0 {
						test.Fatalf("real status failed: %s%s", result.Stdout, result.Stderr)
					}
					return
				}
				diagnostic := "gap changed"
				if mutation == "missing fixture" {
					diagnostic = "missing-host-status-mutant.a"
				}
				if result.Exit == 0 || !strings.Contains(result.Stdout+result.Stderr, diagnostic) {
					test.Fatalf(
						"directory oracle failed to catch %s: exit=%d %s%s",
						mutation,
						result.Exit,
						result.Stdout,
						result.Stderr,
					)
				}
				test.Logf("directory oracle caught %s: %s%s", mutation, result.Stdout, result.Stderr)
			})
		}
	}
}

// childTestTimeout is a child test binary's -test.timeout, taken from the parent's own deadline less
// a margin to report the child's result, so the child dies only when the parent would. A fixed clock
// is a guess at the slowest box: TestHostConfigurationFixtureReaders' 30s child outran it on an
// 8-core box with the package running beside it (#q89xaef).
func childTestTimeout(test *testing.T) []string {
	if deadline, ok := test.Deadline(); ok {
		remaining := time.Until(deadline) - 5*time.Second
		if remaining < time.Second {
			remaining = time.Second
		}
		return []string{"-test.timeout=" + remaining.String()}
	}
	return nil
}

// A child's clock is the parent's, less the margin: a fixed one turns a loaded box's slow child red
// for the box's reason (#q89xaef). Under go test's default 10m deadline, 30s is far outside the band.
func TestChildTestTimeoutFollowsTheParentsDeadline(test *testing.T) {
	test.Parallel()
	deadline, ok := test.Deadline()
	arguments := childTestTimeout(test)
	if !ok {
		// With -timeout 0 the parent runs unbounded, so the child gets no flag and runs unbounded too.
		if arguments != nil {
			test.Fatalf("no parent deadline must give the child no -test.timeout, got %q", arguments)
		}
		return
	}
	if len(arguments) != 1 || !strings.HasPrefix(arguments[0], "-test.timeout=") {
		test.Fatalf("want one -test.timeout flag, got %q", arguments)
	}
	child, parseDurationError := time.ParseDuration(strings.TrimPrefix(arguments[0], "-test.timeout="))
	if parseDurationError != nil {
		test.Fatal(parseDurationError)
	}
	want := time.Until(deadline) - 5*time.Second
	if want < time.Second {
		want = time.Second
	}
	if child > want+time.Second || child < want-10*time.Second {
		test.Fatalf("child timeout %v must follow the parent's deadline (want about %v)", child, want)
	}
}
