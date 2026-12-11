package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Pending work must stop at the first uncaught throw, including a rejection Node promotes to one.
func TestOracleUncaughtExitStopsPendingTimers(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/oracle/testdata/uncaught_exit/*.mjs
	for _, name := range []string{"two_timers", "top_level", "promise_job"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/uncaught_exit", name+".mjs"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			got := execute(
				test,
				"node",
				"--disable-warning=ExperimentalWarning",
				filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
				path,
			)
			if !oracleUncaughtExitMatches(got) {
				test.Fatalf("uncaught throw must stop pending timers: %+v", got)
			}
			plain := execute(test, "node", path)
			if plain.exitCode != 1 ||
				len(plain.stdout) != 0 ||
				!strings.Contains(string(plain.stderr), "Error: uncaught exit\n") {
				test.Fatalf("plain Node must stop pending timers: %+v", plain)
			}
			test.Logf("plain Node: exit %d, stderr %q", plain.exitCode, plain.stderr)
		})
	}
}

func oracleUncaughtExitMatches(got run) bool {
	return got.exitCode == 70 && len(got.stdout) == 0 && string(got.stderr) == "adamic: panic: Error: uncaught exit\n"
}

// Restore the old handler in a private bundle: the same two-timer assertion must reject its output.
func TestOracleUncaughtExitCodeMutantKeepsTimerAlive(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/oracle/node/node.mjs
	// Reads: go/tests/oracle/node/adamic.mjs
	// Reads: go/tests/oracle/node/json_encode.mjs
	// Reads: go/tests/oracle/node/json_decode.mjs
	// Reads: go/tests/oracle/testdata/uncaught_exit/two_timers.mjs
	directory := test.TempDir()
	for _, name := range []string{"node.mjs", "adamic.mjs", "json_encode.mjs", "json_decode.mjs"} {
		data, readError := os.ReadFile(filepath.Join(repository, "go", "tests", "oracle", "node", name))
		if readError != nil {
			test.Fatal(readError)
		}
		if name == "adamic.mjs" {
			anchor := "process.stderr.write(`adamic: panic: ${message}\\n`);\n    process.exit(70);\n});"
			if strings.Count(string(data), anchor) != 1 {
				test.Fatal("uncaught exit mutant anchor changed")
			}
			data = []byte(strings.Replace(
				string(data),
				anchor,
				strings.Replace(anchor, "process.exit(70)", "process.exitCode = 70", 1),
				1,
			))
		}
		if writeError := os.WriteFile(filepath.Join(directory, name), data, 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/uncaught_exit/two_timers.mjs"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	got := execute(test, "node", "--disable-warning=ExperimentalWarning", filepath.Join(directory, "node.mjs"), path)
	if oracleUncaughtExitMatches(got) {
		test.Fatal("exitCode mutant survived the two-timer assertion")
	}
	if got.exitCode != 70 ||
		string(got.stdout) != "pending timer\n" ||
		string(got.stderr) != "adamic: panic: Error: uncaught exit\n" {
		test.Fatalf("mutant must fail only because the pending timer ran: %+v", got)
	}
	test.Log("caught by TestOracleUncaughtExitStopsPendingTimers/two_timers: pending timer printed")
}
