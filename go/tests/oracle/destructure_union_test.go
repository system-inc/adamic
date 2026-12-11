package oracle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
)

var destructureUnionFixtures = []string{"semver", "null", "former_stops", "object", "closure"}

func init() {
	for _, name := range destructureUnionFixtures {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{
			"go/tests/oracle/testdata/destructure_union_" + name + ".a", true, false,
		})
	}
}

// A destructured Union reads the boxed field just as a property read does. The
// null fixture distinguishes a default from ??, and the object and closure
// fixtures exercise ownership of boxed references copied into locals.
func TestDestructureUnionAgrees(test *testing.T) {
	test.Parallel()
	for _, name := range destructureUnionFixtures {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			relative := "go/tests/oracle/testdata/destructure_union_" + name + ".a"
			for _, backend := range []string{"native", "sanitized", "javascript", "wasi"} {
				test.Run(backend, func(test *testing.T) {
					test.Parallel()
					if backend != "wasi" {
						loomViewsDAgreesBackend(test, relative, backend)
						return
					}
					if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
						test.Skip("set ADAMIC_ORACLE_WASI=1 to run the WASI oracle")
					}
					path, absolutePathError := filepath.Abs(filepath.Join(repository, relative))
					if absolutePathError != nil {
						test.Fatal(absolutePathError)
					}
					want := onNode(test, path)
					program, loweredError := lowered(test, path)
					if loweredError != nil {
						test.Fatal(loweredError)
					}
					got := onWasi(test, native.C(program))
					if diff := disagreement(want, got); diff != "" {
						test.Errorf("wasi: %s, stderr %q", diff, got.stderr)
					}
				})
			}
		})
	}
}
