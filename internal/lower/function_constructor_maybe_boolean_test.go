package lower

import (
	"errors"
	"testing"
)

const functionConstructorRequiredFlag = "interface S { kind: number; flag: boolean | undefined }"

func functionConstructorFlagProgram(fields, body, tail string) string {
	return fields + `
interface Allocator { getConstructor(): new (kind: number) => S }
function F(this: S, kind: number): void {
` + body + `
}
const allocator: Allocator = { getConstructor: () => F as any };
const value = new (allocator.getConstructor())(7);
` + tail
}

const functionConstructorFlagWrites = "    this.kind = kind;\n    this.flag = false;"

// The packed field agrees on both backends. The old slotless check rejects it.
func TestFunctionConstructorRequiredMaybeBooleanAgrees(t *testing.T) {
	t.Parallel()
	source := functionConstructorFlagProgram(functionConstructorRequiredFlag, functionConstructorFlagWrites, `
console.log(String(value.flag));
value.flag = true;
console.log(String(value.flag));
value.flag = false;
console.log(String(value.flag));
`)
	program := lowersAndAgreesWithNodeAs(t, source, ".ts")
	const want = "false\ntrue\nfalse\n"
	code, out, errs := brandedNative(t, program)
	if code != 0 || out != want {
		t.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and stdout %q", code, out, errs, want)
	}
}

// sourceSlotScalarWrite still stops a checked write of undefined after construction.
func TestFunctionConstructorMaybeBooleanUndefinedWriteStops(t *testing.T) {
	t.Parallel()
	source := functionConstructorFlagProgram(functionConstructorRequiredFlag, functionConstructorFlagWrites,
		"value.flag = undefined;\nconsole.log(String(value.flag));\n")
	_, err := lowerSourceAs(t, source, ".ts")
	const want = "writing undefined or null into a checked field, whose checked write can't change the representation its slot holds"
	var notYet *NotYet
	if !errors.As(err, &notYet) || notYet.What != want {
		t.Fatalf("want NotYet %q, got %v", want, err)
	}
}

// functionConstructorWrites refuses any read of this in a constructor, so no packed byte can
// be read before it is laid. Admitting the read past eligibility loses the cast refusal.
func TestFunctionConstructorMaybeBooleanReadBeforeWriteRefused(t *testing.T) {
	t.Parallel()
	source := functionConstructorFlagProgram(functionConstructorRequiredFlag,
		"    this.kind = this.flag === undefined ? kind : 0;\n    this.flag = undefined;",
		"console.log(String(value.kind));\n")
	node := runAgreementNode(t, writeAgreementSource(t, "main.ts", source))
	if node.code != 0 || string(node.stdout) != "7\n" {
		t.Fatalf("Node: exit %d stdout %q, want exit 0 and stdout %q", node.code, node.stdout, "7\n")
	}
	_, err := lowerSourceAs(t, source, ".ts")
	const what = "a cast the runtime can't check: a cast from (this: S, kind: number) => void to any, where any has no type to check"
	const fix = "type it: give the value its type where it's made, and cast from that type (adamic/no-explicit-any)"
	var refused *Refused
	if !errors.As(err, &refused) || refused.What != what || refused.Fix != fix {
		t.Fatalf("want refusal %q with fix %q, got %v", what, fix, err)
	}
}

// An optional boolean is still slotless here. Admitting all MaybeBoolean fields loses this stop.
func TestFunctionConstructorOptionalMaybeBooleanStops(t *testing.T) {
	t.Parallel()
	source := functionConstructorFlagProgram("interface S { kind: number; flag?: boolean }",
		"    this.kind = kind;\n    this.flag = true;", "console.log(String(value.kind));\n")
	requireFunctionConstructorFieldStop(t, source, "boolean | undefined")
}

// Every declaration must be required. Checking only the required declaration or admitting
// all MaybeBoolean fields loses this stop for the intersection's combined property.
func TestFunctionConstructorMixedMaybeBooleanDeclarationsStop(t *testing.T) {
	t.Parallel()
	source := functionConstructorFlagProgram(`
interface RequiredFlag { kind: number; flag: boolean | undefined }
interface OptionalFlag { flag?: boolean }
type S = RequiredFlag & OptionalFlag;
`, "    this.kind = kind;\n    this.flag = true;", "console.log(String(value.kind));\n")
	requireFunctionConstructorFieldStop(t, source, "boolean | undefined")
}

// A general union still has no field slot here. Admitting all slotless fields loses this stop.
func TestFunctionConstructorUnionFieldStops(t *testing.T) {
	t.Parallel()
	source := functionConstructorFlagProgram("interface S { kind: number; flag: string | number }",
		"    this.kind = kind;\n    this.flag = kind;", "console.log(String(value.kind));\n")
	requireFunctionConstructorFieldStop(t, source, "string | number")
}

func requireFunctionConstructorFieldStop(t *testing.T, source, fieldType string) {
	t.Helper()
	_, err := lowerSourceAs(t, source, ".ts")
	want := "a function constructor field of type " + fieldType
	var notYet *NotYet
	if !errors.As(err, &notYet) || notYet.What != want {
		t.Fatalf("want NotYet %q, got %v", want, err)
	}
}
