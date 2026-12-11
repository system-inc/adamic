package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

func init() {
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/presence_refused/optional_field_write.a", false, false})
}

// in that narrows a union of object types is refused, not left for later: Node runs the source, and
// the whole diagnostic is pinned, so a lowering that trusts the narrowed member can't slip back in.
// Ruling: Adamic.md#narrowing.in-operator.
func TestInUnionNarrowingIsRefused(test *testing.T) {
	test.Parallel()
	path := "go/tests/oracle/testdata/presence_refused/in_union_narrowing.a"
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if truth := onNode(test, absolute); truth.exitCode != 0 || len(truth.stderr) != 0 {
		test.Fatalf("source Node: exit %d stderr %q", truth.exitCode, truth.stderr)
	}
	_, loweredError := lowered(test, absolute)
	var refused *lower.Refused
	if !errors.As(loweredError, &refused) {
		test.Fatalf("want a refusal, got %v", loweredError)
	}
	expected, readError := os.ReadFile(strings.TrimSuffix(absolute, ".a") + ".refused")
	if readError != nil {
		test.Fatal(readError)
	}
	got := strings.ReplaceAll(refused.Error(), strings.TrimSuffix(absolute, path), "")
	if got != strings.TrimSpace(string(expected)) {
		test.Fatalf("diagnostic: got %q, want %q", got, strings.TrimSpace(string(expected)))
	}
}

// This witness must stop at its registered construct, with the same reason.
func TestAbsentOptionalOwnFieldWriteRefusalPin(test *testing.T) {
	test.Parallel()
	path := "go/tests/oracle/testdata/presence_refused/optional_field_write.a"
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, absolute)
	const reason = "writing a possibly absent optional own field"
	const location = "optional_field_write.a:9:"
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) ||
		!strings.Contains(loweredError.Error(), reason) ||
		!strings.Contains(notYet.Where, location) {
		test.Fatalf("want located refusal %q at %s: %v", reason, location, loweredError)
	}
	expected, readError := os.ReadFile(strings.TrimSuffix(absolute, ".a") + ".refused")
	if readError != nil {
		test.Fatal(readError)
	}
	got := strings.ReplaceAll(loweredError.Error(), strings.TrimSuffix(absolute, path), "")
	if got != strings.TrimSpace(string(expected)) {
		test.Fatalf("diagnostic: got %q, want %q", got, strings.TrimSpace(string(expected)))
	}
	test.Logf("%v", loweredError)
}
