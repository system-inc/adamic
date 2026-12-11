package lower

import (
	"strings"
	"testing"
)

// An overload whose implementation writes its parameter through a shorthand destructuring, ({ x } = other),
// before returning it: censusReturnProof found writes through GetSymbolAtLocation, which on a shorthand name
// answers the property, so the reassigned parameter was taken for the argument the overload typed, the narrow
// result proven and the call's check erased (a 1 holding 7, and a Narrow read past a Wide's fields). The
// write now disables the proof: in .ts the call keeps its check and stops, as a plain write already did, and
// in .a the set is refused. Mutant: the shorthand arm dropped, and both rows lower unchecked.
const overloadShorthandWriteShape = "const other: { x: number } = { x: 7 };\nfunction pick(x: 1): 1;\nfunction pick(x: number): number {\n    ({ x } = other);\n    return x;\n}\nconst one: 1 = pick(1);\nconsole.log(`${one === 1 ? \"one\" : \"other\"} ${one + 1}`);\n"

func TestOverloadShorthandWriteKeepsTheCheck(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(test, overloadShorthandWriteShape, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("want it lowered with the call's result check, got %v", lowerSourceAsError)
	}
	code, stdout, stderr := brandedNative(test, program)
	if code != 70 ||
		stdout != "" ||
		!strings.Contains(stderr, "overload 1 of pick result at ") ||
		!strings.Contains(stderr, ": expected 1") {
		test.Fatalf("want the check to stop the 7 at the call, got exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestOverloadShorthandWriteIsRefusedInA(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, overloadShorthandWriteShape, ".a")
	if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), "overload 1 of pick result") {
		test.Fatalf("want overload 1 of pick refused at its declaration for its result, got %v", lowerSourceAsError)
	}
}
