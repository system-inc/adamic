package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// Writes through a union that fit every member still compile and agree with Node (#yawc0z5).
func init() {
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/union_write_fits.a", true, false})
}

// A write through a union whose value doesn't fit every member's slot is refused, in .a and .ts,
// for every write form tsc accepts: Language's H1 probes, each of which prints NaN or throws on
// Node where native read the wrong bits (ruled Oct 18). Each program's whole diagnostic is pinned in
// its .refused file. Mutant: unionSlotWriteRefusal returning nil, which lowers every one of them.
func TestUnionSlotWritesAreRefused(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/union_write_refused"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".a") && !strings.HasSuffix(name, ".ts") {
			continue
		}
		programs++
		path := directory + "/" + name
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, absolute)
			var refused *lower.Refused
			if !errors.As(loweredError, &refused) {
				test.Fatalf("want a refusal, got %v", loweredError)
			}
			expected, readError := os.ReadFile(
				strings.TrimSuffix(strings.TrimSuffix(absolute, ".a"), ".ts") + ".refused",
			)
			if readError != nil {
				test.Fatal(readError)
			}
			got := strings.ReplaceAll(refused.Error(), strings.TrimSuffix(absolute, path), "")
			if got != strings.TrimSpace(string(expected)) {
				test.Fatalf("diagnostic: got %q, want %q", got, strings.TrimSpace(string(expected)))
			}
		})
	}
	if programs != 13 {
		test.Fatalf(
			"%d programs in %s, want 13: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}
