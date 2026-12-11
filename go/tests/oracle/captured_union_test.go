package oracle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// capturedUnionPins are #n7sx9gz's programs: a let whose members are held differently (an object, a
// string literal, undefined), captured by the closures that write and read it. Each is held to Node,
// and to the pinned output too, so an agreement on the wrong text can't pass.
var capturedUnionPins = []struct{ name, want string }{
	{
		"class",
		"start undefined false\nstep 0 session first true object\nstep 1 stopping true string\nstep 2 undefined false undefined\nenabled\nenable while profiled\ndisabled profiled during stopping\nnothing to disable\nenable while stopping\nenabled\nafter a write the cell says string\nstopping\n",
	},
	{
		"object",
		"start undefined false\nstep 0 session first true object\nstep 1 stopping true string\nstep 2 undefined false undefined\nenabled\nenable while profiled\ndisabled profiled during stopping\nnothing to disable\nenable while stopping\nenabled\nafter a write the cell says string\nstopping\n",
	},
	{
		"by_value",
		"step 0 false false false false true\nstep 1 true true true true false\nstep 2 false false false false true\nstep 3 true true true true false\nthe cell holds the word\nthe cell holds something else\nthe cell holds the word\n",
	},
	{
		"released",
		"first 0 of 3, stopping, undefined, second 0 of 3, third 0 of 3, stopping, last 0 of 3\nfirst 1 of 3, stopping, undefined, second 1 of 3, third 1 of 3, stopping, last 1 of 3\nfirst 2 of 3, stopping, undefined, second 2 of 3, third 2 of 3, stopping, last 2 of 3\n",
	},
	{
		"nested",
		"no base\none base ./base.json\n3 bases ./a.json+./b.json+./c.json\n2 bases ./a.json+./b.json\none base ./base.json\nno base\nno base\n",
	},
	{"alternating", "first\nstopping\nundefined\nlast\nstopping\n"},
	{
		"graph",
		"held undefined, held first, held stopping, held undefined, held again 3, held again 4, held stopping\nheld undefined, held first, held stopping, held undefined, held again 3, held again 4, held stopping\n",
	},
	{
		"cycle",
		"undefined, session first 0, stopping, session second 0, undefined, session last 0\nundefined, session first 1, stopping, session second 1, undefined, session last 1\n",
	},
}

// Each pin is committed as .ts and run as .a too, from the same text, so both dialects are held to
// one program. Every build is asked whether it let go of everything: the sanitized one by the shared
// leak check, and the counted one by its own counts, where an overwritten member never released reads
// as a value leaked.
func TestCapturedUnionAgrees(test *testing.T) {
	test.Parallel()
	for _, pin := range capturedUnionPins {
		for _, extension := range []string{".ts", ".a"} {
			test.Run(pin.name+extension, func(test *testing.T) {
				test.Parallel()
				path := capturedUnionSource(test, pin.name, extension)
				program, loweredError := lowered(test, path)
				if loweredError != nil {
					test.Fatal(loweredError)
				}
				// graph's cell is captured by methods on a cycle; cycle's is on one itself (Memory's m3:
				// the Session it holds keeps a closure that keeps it), and the rule holds it.
				if (pin.name == "graph" || pin.name == "cycle") && !capturedUnionGraphCell(program, "active") {
					test.Fatalf("active's cell isn't a graph cell, so the %s pin doesn't pin one", pin.name)
				}
				capturedUnionRuns(test, path, program, pin.want)
			})
		}
	}
}

// capturedUnionSource writes a pin's committed .ts text to a file of the given extension.
func capturedUnionSource(test *testing.T, name, extension string) string {
	test.Helper()
	source, readError := os.ReadFile(filepath.Join(repository, "go/tests/oracle/testdata/captured_union", name+".ts"))
	if readError != nil {
		test.Fatal(readError)
	}
	path := filepath.Join(test.TempDir(), name+extension)
	if writeError := os.WriteFile(path, source, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

// capturedUnionGraphCell is whether the captured local of that name lives in a graph cell.
func capturedUnionGraphCell(program *ir.Program, name string) bool {
	for _, local := range program.Locals {
		if local.Name == name && local.Captured && local.GraphCell {
			return true
		}
	}
	return false
}

// capturedUnionRuns holds a lowered pin to Node and to want, natively, sanitized with the leak check,
// on the counted build with its counts, and on JavaScript.
func capturedUnionRuns(test *testing.T, path string, program *ir.Program, want string) {
	test.Helper()
	truth := onNode(test, path)
	if truth.exitCode != 0 || string(truth.stdout) != want {
		test.Fatalf("Node: exit %d, stdout %q, want %q, stderr %q", truth.exitCode, truth.stdout, want, truth.stderr)
	}
	test.Run("native", func(test *testing.T) {
		test.Parallel()
		got := releasedUncached(test, program)
		if difference := disagreement(truth, got); difference != "" {
			test.Errorf("%s: got stdout %q, stderr %q", difference, got.stdout, got.stderr)
		}
	})
	test.Run("sanitized", func(test *testing.T) {
		test.Parallel()
		got, leaked, comparable := nativelyCheckingLeaks(test, program, true)
		if leaked != "" {
			test.Errorf("leaks: %s", leaked)
		}
		if !comparable {
			return
		}
		if difference := disagreement(truth, got); difference != "" {
			test.Errorf("%s: got stdout %q, stderr %q", difference, got.stdout, got.stderr)
		}
	})
	test.Run("counted", func(test *testing.T) {
		test.Parallel()
		binary := filepath.Join(test.TempDir(), "counted")
		if buildError := native.Build(
			native.C(program),
			binary,
			native_runtime.Options{Count: true},
		); buildError != nil {
			test.Fatal(buildError)
		}
		got := execute(test, binary)
		if report := leak_check.Unbalanced(leakRun(got)); report != "" {
			test.Errorf("counts: %s", report)
		}
		if string(got.stdout) != want {
			test.Errorf("got stdout %q", got.stdout)
		}
		if match := leak_check.CountsLine.FindSubmatch(got.stderr); match != nil {
			test.Logf("counts: allocations %s, frees %s, in regions %s", match[1], match[2], match[6])
		}
	})
	test.Run("javascript", func(test *testing.T) {
		test.Parallel()
		got := onJavaScriptBackend(test, program)
		if difference := disagreement(truth, got); difference != "" {
			test.Errorf("%s: got stdout %q, stderr %q", difference, got.stdout, got.stderr)
		}
	})
}
