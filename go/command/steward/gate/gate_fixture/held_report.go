package gate_fixture

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// WriteReportsVariable, set to 1, has HoldsReport write each report it is handed as the golden it holds the next run
// to, rather than comparing: `ADAMIC_STEWARD_WRITE_REPORTS=1 go test -run <test> ./<package>/`.
const WriteReportsVariable = "ADAMIC_STEWARD_WRITE_REPORTS"

// heldReportsDirectory holds each golden HoldsReport compares with, under the package's testdata.
const heldReportsDirectory = "unchanged_reports"

// heldReportSuffix ends each golden's name. A golden holds a report's JSON lines, but a .jsonl file reads as data to
// ahra's push hook, which refuses one on a push to the public repository (records.dataSuffixes), so it is text.
const heldReportSuffix = ".txt"

// reportSeconds is a time a report keeps, which no two runs share.
var reportSeconds = regexp.MustCompile(`"seconds":[0-9.eE+-]+`)

// reportEndSum is the sha256 of a report's bytes on its end line, which its seconds move.
var reportEndSum = regexp.MustCompile(`(?m)^(steward-report-end: [0-9]+) [0-9a-f]{64}$`)

// HoldsReport holds run's report to the golden testdata/unchanged_reports/<name>.txt, byte for byte once what moves
// from run to run is written the same way: each seconds as 0, the end line's sum as zeros, the test's temporary
// directories as testToken and temporaryToken, and each of commits, whose names a fixture's content can move, as
// `{{commit <n>}}`, n its place among them from 1. It holds a step's verdict and every word its report says to what the
// step said when the golden was written, so a change to where the step reads or runs that must leave the line as it
// was is shown to (#rn5cz2q). A run of the real tools is passed over, since what they said this time no golden holds:
// only the recorded run, whose tools say the same each time, is held.
func HoldsReport(test *testing.T, run Verified, name string, commits ...string) {
	test.Helper()
	if strings.HasSuffix(test.Name(), "/RealTools") {
		test.Logf("the real tools' run isn't held to %s's report, since their words differ each run", name)
		return
	}
	held := heldReport(run.Report, testBase(test), commits)
	path := filepath.Join("testdata", heldReportsDirectory, name+heldReportSuffix)
	if os.Getenv(WriteReportsVariable) == "1" {
		if makeError := os.MkdirAll(filepath.Dir(path), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(path, held, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		return
	}
	golden, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatalf("%v: write it with %s=1", readError, WriteReportsVariable)
	}
	if !bytes.Equal(held, golden) {
		test.Errorf("%s's report isn't the one %s holds, so the step said something else than it did when the "+
			"golden was written:\n%s\nwant\n%s", name, path, held, golden)
	}
}

// heldReport is report as HoldsReport compares it, base the directory the test's temporary directories sit in.
func heldReport(report []byte, base string, commits []string) []byte {
	held := reportSeconds.ReplaceAll(report, []byte(`"seconds":0`))
	held = reportEndSum.ReplaceAll(held, []byte("$1 "+strings.Repeat("0", 64)))
	text := tokened(string(held), base)
	for index, commit := range commits {
		text = strings.ReplaceAll(text, commit, fmt.Sprintf("{{commit %d}}", index+1))
	}
	return []byte(text)
}
