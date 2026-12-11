package oracle

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// A statement that hands a fresh function's object to a parameter that flows nowhere gets a region,
// and the object is freed when the statement ends (go/compiler/native/region_plan.go, #22h1bv2). A parameter
// stored into an outer array, by index or by push, outlives the call, so escapes must mark it and the
// object stays on the heap: in a region, the array would point at freed memory by the next statement.
// control.a pins that the region path is live for this shape, so the stores' missing regions are
// escapes' doing and not a shape that never gets one. `return p.x` would mark the escape on its own, a
// Property followed to the parameter, so each keep returns a Binary, which escaping consumes, or
// nothing. Each program agrees with Node on the JavaScript backend and natively under ASan with leak
// detection. The mutant, escapes' SetIndex arm removed, is in testdata/region_index_store/mutants.md.
const regionIndexStoreDirectory = "go/tests/oracle/testdata/region_index_store"

// regionIndexStoreAgrees runs one program Node's way, the JavaScript backend's and natively sanitized,
// holds all three to the pinned text, and returns the program's C for its region assertion.
func regionIndexStoreAgrees(test *testing.T, name, want string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, regionIndexStoreDirectory, name))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if truth.exitCode != 0 || string(truth.stdout) != want || len(truth.stderr) != 0 {
		test.Fatalf("Node: %d %q %s", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	if difference := disagreement(truth, onJavaScriptBackend(test, program)); difference != "" {
		test.Fatalf("JavaScript backend: %s", difference)
	}
	code := native.C(program)
	binary := filepath.Join(test.TempDir(), "program")
	if buildError := native.Build(code, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	result := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=1"}, binary)
	if difference := disagreement(truth, result); difference != "" {
		test.Fatalf("native: %s %d %q %s", difference, result.exitCode, result.stdout, result.stderr)
	}
	return code
}

func TestRegionIndexStoreControl(test *testing.T) {
	test.Parallel()
	code := regionIndexStoreAgrees(test, "control.a", "9\n")
	if !strings.Contains(code, "ADAMIC_REGION") {
		test.Fatal(
			"control.a's statement holds no region: the region path isn't live for this shape, so the stores' missing regions prove nothing",
		)
	}
}

func TestRegionIndexStoreKeepsObjectOffRegion(test *testing.T) {
	test.Parallel()
	code := regionIndexStoreAgrees(test, "index_store.a", "9 p7 7\n")
	if strings.Contains(code, "ADAMIC_REGION") {
		test.Fatal("index_store.a's C holds a region: the object stored into outer[0] is freed when its statement ends")
	}
}

// keep returns nothing here, so no return can mark the escape: the SetIndex arm is all there is.
func TestRegionVoidIndexStoreKeepsObjectOffRegion(test *testing.T) {
	test.Parallel()
	code := regionIndexStoreAgrees(test, "void_index_store.a", "p7 7\n")
	if strings.Contains(code, "ADAMIC_REGION") {
		test.Fatal(
			"void_index_store.a's C holds a region: the object stored into outer[0] is freed when its statement ends",
		)
	}
}

// The push isn't the SetIndex arm's to mark. outer.push(p) lowers to an ir.ArrayPush, which isn't
// pure and so isn't a consumer (borrow.go's consumes), and escaping's general rule, the operand check
// at the end of derived, marks the parameter it holds as escaping.
func TestRegionPushStoreKeepsObjectOffRegion(test *testing.T) {
	test.Parallel()
	code := regionIndexStoreAgrees(test, "push_store.a", "9 p7 2\n")
	if strings.Contains(code, "ADAMIC_REGION") {
		test.Fatal("push_store.a's C holds a region: the object pushed onto outer is freed when its statement ends")
	}
}

// A number returned off the parameter is a copy, so it lets nothing out, and the statement keeps its
// region (#1jch5ez). Mutant: region.go's derived follows every Property to its object again, and
// look's return marks the escape, so this program's C holds no region.
func TestRegionScalarReturnGetsRegion(test *testing.T) {
	test.Parallel()
	code := regionIndexStoreAgrees(test, "scalar_return.a", "7\n")
	if !strings.Contains(code, "ADAMIC_REGION") {
		test.Fatal("scalar_return.a's statement holds no region: returning p.x was taken for the parameter escaping")
	}
}

// A string returned off the parameter is held by reference, so it lets the parameter escape and the
// object stays on the heap (#1jch5ez's other side). Mutant: String among derived's scalars, and this
// program's C holds a region whose label is read after the region ends, which ASan reports.
func TestRegionStringReturnKeepsObjectOffRegion(test *testing.T) {
	test.Parallel()
	code := regionIndexStoreAgrees(test, "string_return.a", "p7 2\n")
	if strings.Contains(code, "ADAMIC_REGION") {
		test.Fatal("string_return.a's C holds a region: the label returned out of the region is read after it ends")
	}
}

// A getter that keeps its receiver, read as a number, lets the parameter escape (Runtime's condition on
// #1jch5ez): the read is a dispatcher's call with p as its argument (finishAccessors), which escaping
// judges as a call, so make(7) stays on the heap. Mutant: escaping's Call case lets the arguments of a
// call whose result is a scalar go, and this program's C holds a region whose object the getter kept,
// its label read after the region ends.
func TestRegionGetterReturnKeepsObjectOffRegion(test *testing.T) {
	test.Parallel()
	code := regionIndexStoreAgrees(test, "getter_return.a", "1 b7\n")
	if strings.Contains(code, "ADAMIC_REGION") {
		test.Fatal("getter_return.a's C holds a region: the getter keeps the object past the statement")
	}
}
