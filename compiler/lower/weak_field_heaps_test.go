package lower

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/compiler/load"
)

// finishWeakHeapReads raises two stops whose words an earlier read check could also say: a prototype method
// read as a value, and a branch with no value-preserving conversion. The first-link row names the pass that
// raised each, so these pin that the stop is the heap pass's own (#gshbgts). The programs are internal/oracle's,
// which holds them to their NotYet in TestWeakReadHeapStaysNotYet.
func TestWeakHeapStopsComeFromTheirPass(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, at, reason string }{
		{"method", ":19:17", "a weak field read of prototype method f as a value"},
		{
			"null_loss",
			":17:17",
			"a weak field read of f with no value-preserving conversion from value to union of differently held members",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(
					"..", "..", "internal", "oracle", "testdata", "records_weak_read", "heaps_"+probe.name+".ts",
				),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			loaded, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatalf("Load: %v", loadError)
			}
			program, lowerWithOptionsError := LowerWithOptions(
				context.Background(),
				loaded,
				Options{FirstLinkTraps: true},
			)
			if lowerWithOptionsError != nil {
				test.Fatalf("LowerWithOptions: %v", lowerWithOptionsError)
			}
			for _, trap := range program.Traps {
				if trap.Kind == "NotYet" &&
					trap.Phase == "finishWeakHeapReads" &&
					trap.Reason == probe.reason &&
					trap.Site == path+probe.at {
					return
				}
			}
			test.Fatalf("no finishWeakHeapReads row for %q at %s in %+v", probe.reason, probe.at, program.Traps)
		})
	}
}
