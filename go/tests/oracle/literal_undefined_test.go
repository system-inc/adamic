package oracle

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func init() {
	for _, path := range []string{
		"go/tests/oracle/testdata/e4eec87_u03_discriminated_undefined.a",
		"go/tests/oracle/testdata/e4eec87_u01_undefined_field_widened.a",
	} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}

// Restore the old numeric read and the zero bits of an undefined reference slot. This is valid
// C and runs cleanly under the sanitizers; only Node's output exposes the lost undefined.
func TestLiteralUndefinedOracleCatchesMutant(test *testing.T) {
	test.Parallel()
	for _, fixture := range []string{"e4eec87_u03_discriminated_undefined.a", "e4eec87_u01_undefined_field_widened.a"} {
		test.Run(fixture, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", fixture))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			source := native.C(program)
			read := regexp.MustCompile(`adamic_object_maybe_number\(([^,]+), ([^,]+), (&[^)]+)\)`)
			mutant := read.ReplaceAllString(
				source,
				"adamic_maybe_number_unpack(adamic_object_field($1, $2, $3)->number)",
			)
			mutant = strings.ReplaceAll(mutant, "adamic_maybe_number_pack((adamic_maybe_number){false, 0.0})", "0.0")
			if mutant == source {
				test.Fatal("mutant target absent")
			}
			binary := filepath.Join(test.TempDir(), "mutant")
			if buildError := native.Build(mutant, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
				test.Fatal(buildError)
			}
			result := execute(test, binary)
			if result.exitCode != 0 || len(result.stderr) != 0 {
				test.Fatalf("mutant must finish cleanly: exit %d, stderr %q", result.exitCode, result.stderr)
			}
			if difference := disagreement(onNode(test, path), result); difference != "stdout differs" {
				test.Fatalf("got %q, want stdout differs", difference)
			}
			test.Logf("Node caught restored undefined slot bug: stdout %q", result.stdout)
		})
	}
}
