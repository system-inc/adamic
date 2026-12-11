package oracle

import (
	"errors"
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
	}{"go/tests/oracle/testdata/notyet_element_access/fields.a", false, false})
}

// fields.a writes a fixed object's fields by a finite key, value[key] at line 15, which lowers since
// #13p3y0c (finiteElementWrite), so the witness now stops at its next construct: line 40's object literal
// whose field names are numbers, which methodName doesn't name yet. Without setIndex's fixed-object arm
// it stops at 15 again, "assigning an element of a value" (finite_keyed_write/mutants.md, (a)).
func TestComputedFieldsWriteRefusalPin(test *testing.T) {
	test.Parallel()
	path := "go/tests/oracle/testdata/notyet_element_access/fields.a"
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, absolute)
	const reason = "a computed field name"
	const location = "fields.a:40:"
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) ||
		!strings.Contains(loweredError.Error(), reason) ||
		!strings.Contains(notYet.Where, location) {
		test.Fatalf("want located refusal %q at %s: %v", reason, location, loweredError)
	}
	test.Logf("%v", loweredError)
}
