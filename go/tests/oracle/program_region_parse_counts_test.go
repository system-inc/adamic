package oracle

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

func programParseCountRelative(enabled bool) string {
	return fmt.Sprintf("go/tests/oracle/testdata/program_region/parse.a (Program=%t)", enabled)
}
func init() {
	for _, enabled := range []bool{false, true} {
		key := "Program region: " + programParseCountRelative(enabled)
		countFixtureSources[key] = "go/tests/oracle/testdata/program_region/parse.a"
		additionalFixtureCounts = append(
			additionalFixtureCounts,
			countCase{key, func(test *testing.T) (string, func() string) {
				code, readError := os.ReadFile(filepath.Join(programParseLower(test, enabled), "code.c"))
				if readError != nil {
					test.Fatal(readError)
				}
				manifest, readError := os.ReadFile("testdata/program_region/parse_manifest.json")
				if readError != nil {
					test.Fatal(readError)
				}
				runs := string(code) + strings.Join(
					native_runtime.Flags(native_runtime.Options{Count: true, ProgramRegion: enabled}),
					" ",
				) + string(manifest)
				return countPortable(test, runs, ""), func() string {
					binary := filepath.Join(programParseBuild(test, enabled), "parse")
					name, arguments := pinnedStack(binary, programParseArguments(test)...)
					result := execute(test, name, arguments...)
					match := countsLine.FindSubmatch(result.stderr)
					if result.exitCode != 0 || match == nil {
						test.Fatalf("parse counts: %d %s", result.exitCode, result.stderr)
					}
					if report := leak_check.Unbalanced(leakRun(result)); report != "" {
						test.Fatal(report)
					}
					return fmt.Sprintf(
						"| %s | %s | %s | %s | %s | %s | %s |",
						key,
						match[1],
						match[2],
						match[3],
						match[4],
						match[5],
						match[6],
					)
				}
			}},
		)
	}
}
func TestProgramRegionRecordedCountParseOn(test *testing.T) {
	test.Parallel()
	programRegionRecordedCount(test, programParseCountRelative(true))
}
func TestProgramRegionRecordedCountParseOff(test *testing.T) {
	test.Parallel()
	programRegionRecordedCount(test, programParseCountRelative(false))
}
