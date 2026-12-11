package oracle

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// graphCheckedViewFixtures are the graph programs holding a checked view, each with its runtime count record
// (testdata/counts/runtime/internal/oracle/testdata/graph_checked_views/).
var graphCheckedViewFixtures = []string{
	"go/tests/oracle/testdata/graph_checked_views/read.ts",
	"go/tests/oracle/testdata/graph_checked_views/stored.ts",
	"go/tests/oracle/testdata/graph_checked_views/tagged.ts",
}

func init() {
	for _, path := range graphCheckedViewFixtures {
		additionalFixtureCounts = append(additionalFixtureCounts, countCase{
			path,
			func(test *testing.T) (string, func() string) { return counted(test, path, false, nil, false, false) },
		})
	}
}

// A graph program holds checked views since slice 3 of #ztpcwrr (#ef727kr): a view owns nothing, so a
// read through it retains as any read does, and a write through it takes writeProperty's graph hold.
// Each fixture puts the viewed objects on a cycle 1,000 times in a function, so every turn's cycle is
// a graph region that must free whole, and holds the answer to Node and the counted build. They're .ts,
// where a downcast stays a checked view (in .a it's refused, #m8dvvmf). Writing a field of a type a
// view checks (Node and Identifier here) is NotYet without a source-slot certificate, and a legacy
// view's field can't hold a reference yet, so each cycle closes through a holder no view checks. The
// write is a view stored into the holder's graph slot, which the graph hold takes as any store.
//
// Mutant: graphAdoptionBoundary's refusal of ViewOrigins and CheckedFields put back stops every
// fixture before it lowers.
func TestGraphCheckedViews(test *testing.T) {
	test.Parallel()
	for _, fixture := range graphCheckedViewFixtures {
		test.Run(filepath.Base(fixture), func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, fixture))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			if len(program.GraphTypes) == 0 {
				test.Fatal("not a graph program, so it pins nothing about one")
			}
			truth := onNode(test, path)
			got, _ := natively(test, program)
			if difference := disagreement(truth, got); difference != "" {
				test.Fatalf(
					"native: %s; Node %q; native %q; stderr %q",
					difference,
					truth.stdout,
					got.stdout,
					got.stderr,
				)
			}
			counted := filepath.Join(test.TempDir(), "counted")
			if buildError := native.Build(
				native.C(program),
				counted,
				native_runtime.Options{Count: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			ran := execute(test, counted)
			if report := leak_check.Unbalanced(
				leak_check.Run{Stdout: ran.stdout, Stderr: ran.stderr, ExitCode: ran.exitCode},
			); report != "" {
				test.Fatal(report)
			}
		})
	}
}
