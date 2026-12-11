package oracle

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/e4eec87_u02_optional_absent.a",
		"go/tests/oracle/testdata/literal_optional_shapes.a",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}

// The old required-field lookup still compiles, but panics instead of returning typed undefined.
func TestLiteralOptionalOracleCatchesMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/e4eec87_u02_optional_absent.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	source := native.C(program)
	mutant := strings.ReplaceAll(source, "adamic_object_optional_field(", "adamic_object_field(")
	if mutant == source {
		test.Fatal("mutant target absent")
	}
	binary := filepath.Join(test.TempDir(), "mutant")
	if buildError := native.Build(mutant, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	result := execute(test, binary)
	if result.exitCode != 70 || !strings.Contains(
		string(result.stderr),
		"a field missing from this object, where a narrowing kept across a call that rewrote the property said it is there",
	) {
		test.Fatalf("want restored missing-field panic: exit %d, stderr %q", result.exitCode, result.stderr)
	}
	if disagreement(onNode(test, path), result) == "" {
		test.Fatal("Node did not catch mutant")
	}
	test.Log("Node caught restored required-field lookup: missing-field panic, exit 70")
}
