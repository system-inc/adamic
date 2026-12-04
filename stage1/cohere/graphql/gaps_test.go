package graphql

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/system-inc/adamic/internal/compiler_job_server"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// gaps are `GAPS.md`'s smallest programs, each with what Node prints running it, and where stage 0 stands
// on it: refused with the words `GAPS.md` records (notYet), lowered to C that clang refuses with the words
// it records (badC), or closed (neither), when it must lower and print natively what it prints on Node,
// leaking nothing. So when a gap moves, this test says so, and the port's workaround for it can go.
var gaps = []struct {
	path   string
	notYet string
	badC   string
	stdout string
}{
	{path: "gaps/1_throwing_function_value.ts", stdout: "too long: bb\n"},
	{
		path:   "gaps/2_error_made_elsewhere.ts",
		notYet: "throwing an Error that isn't made where it's thrown or caught by the catch around it",
		stdout: "Unexpected token at 3.\n",
	},
}

func TestEachGapStandsWhereGapsMdSaysItDoes(test *testing.T) {
	test.Parallel()
	for _, gap := range gaps {
		test.Run(gap.path, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(gap.path)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			// What the program means, whatever stage 0 makes of it.
			nodeRun := onNode(test, path)
			if nodeRun.exitCode != 0 || string(nodeRun.stdout) != gap.stdout {
				test.Fatalf(
					"on Node: exit %d, stdout %q; GAPS.md records %q",
					nodeRun.exitCode,
					nodeRun.stdout,
					gap.stdout,
				)
			}

			program, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatalf("Load: %v", loadError)
			}
			lowered, lowerError := lower.Lower(context.Background(), program)
			if gap.notYet != "" {
				if lowerError == nil {
					test.Fatalf(
						"this gap lowers now: mark it closed here and in GAPS.md, and undo the port's workaround for it (grep -n 'gap N' *.ts)",
					)
				}
				var notYet *lower.NotYet
				if !errors.As(lowerError, &notYet) {
					test.Fatalf("stage 0 refuses another way now: %v", lowerError)
				}
				if notYet.What != gap.notYet {
					test.Fatalf("stage 0 refuses with %q now, where GAPS.md records %q", notYet.What, gap.notYet)
				}
				return
			}
			if lowerError != nil {
				test.Fatalf(
					"stage 0 refuses this gap now (%v): record that in GAPS.md, where it says the program lowers",
					lowerError,
				)
			}
			if gap.badC != "" {
				buildError := native.Build(
					native.C(lowered),
					filepath.Join(test.TempDir(), "gap"),
					native_runtime.Options{Sanitize: true},
				)
				if buildError == nil {
					test.Fatalf(
						"clang compiles this gap's C now: mark it closed here and in GAPS.md, and undo the port's workaround for it (grep -n 'gap N' *.ts)",
					)
				}
				if !strings.Contains(buildError.Error(), gap.badC) {
					test.Fatalf("clang refuses this gap's C another way now: %v", buildError)
				}
				return
			}
			sanitized := filepath.Join(gapSanitized(test, gap.path), "port")
			nativeRun := sanitizedRun(test, sanitized)
			if nativeRun.exitCode != 0 || string(nativeRun.stdout) != gap.stdout {
				test.Errorf(
					"natively: exit %d, stdout %q, stderr %q; Node prints %q",
					nativeRun.exitCode,
					nativeRun.stdout,
					nativeRun.stderr,
					gap.stdout,
				)
			}
			if leaked := leaks(test, lowered, sanitized); leaked != "" {
				test.Errorf("leaks:\n%s", leaked)
			}
		})
	}
}
