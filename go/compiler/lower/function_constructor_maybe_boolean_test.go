package lower

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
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
func TestFunctionConstructorRequiredMaybeBooleanAgrees(test *testing.T) {
	test.Parallel()
	source := functionConstructorFlagProgram(functionConstructorRequiredFlag, functionConstructorFlagWrites, `
console.log(String(value.flag));
value.flag = true;
console.log(String(value.flag));
value.flag = false;
console.log(String(value.flag));
`)
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	const want = "false\ntrue\nfalse\n"
	code, out, errs := brandedNative(test, program)
	if code != 0 || out != want {
		test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and stdout %q", code, out, errs, want)
	}
}

// sourceSlotScalarWrite still stops a checked write of undefined after construction.
func TestFunctionConstructorMaybeBooleanUndefinedWriteStops(test *testing.T) {
	test.Parallel()
	source := functionConstructorFlagProgram(functionConstructorRequiredFlag, functionConstructorFlagWrites,
		"value.flag = undefined;\nconsole.log(String(value.flag));\n")
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	const want = "writing undefined or null into a checked field, whose checked write can't change the representation its slot holds"
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || notYet.What != want {
		test.Fatalf("want NotYet %q, got %v", want, lowerSourceAsError)
	}
}

// functionConstructorWrites refuses any read of this in a constructor, so no packed byte can
// be read before it is laid. Admitting the read past eligibility loses the cast refusal.
func TestFunctionConstructorMaybeBooleanReadBeforeWriteRefused(test *testing.T) {
	test.Parallel()
	source := functionConstructorFlagProgram(functionConstructorRequiredFlag,
		"    this.kind = this.flag === undefined ? kind : 0;\n    this.flag = undefined;",
		"console.log(String(value.kind));\n")
	node := runAgreementNode(test, writeAgreementSource(test, "main.ts", source))
	if node.code != 0 || string(node.stdout) != "7\n" {
		test.Fatalf("Node: exit %d stdout %q, want exit 0 and stdout %q", node.code, node.stdout, "7\n")
	}
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	const what = "a cast the runtime can't check: a cast from (this: S, kind: number) => void to any, where any has no type to check"
	const fix = "type it: give the value its type where it's made, and cast from that type (adamic/no-explicit-any)"
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) || refused.What != what || refused.Fix != fix {
		test.Fatalf("want refusal %q with fix %q, got %v", what, fix, lowerSourceAsError)
	}
}

// An optional boolean is still slotless here. Admitting all MaybeBoolean fields loses this stop.
func TestFunctionConstructorOptionalMaybeBooleanStops(test *testing.T) {
	test.Parallel()
	source := functionConstructorFlagProgram("interface S { kind: number; flag?: boolean }",
		"    this.kind = kind;\n    this.flag = true;", "console.log(String(value.kind));\n")
	requireFunctionConstructorFieldStop(test, source, "boolean | undefined")
}

// Every declaration must be required. Checking only the required declaration or admitting
// all MaybeBoolean fields loses this stop for the intersection's combined property.
func TestFunctionConstructorMixedMaybeBooleanDeclarationsStop(test *testing.T) {
	test.Parallel()
	source := functionConstructorFlagProgram(`
interface RequiredFlag { kind: number; flag: boolean | undefined }
interface OptionalFlag { flag?: boolean }
type S = RequiredFlag & OptionalFlag;
`, "    this.kind = kind;\n    this.flag = true;", "console.log(String(value.kind));\n")
	requireFunctionConstructorFieldStop(test, source, "boolean | undefined")
}

// A general union still has no field slot here. Admitting all slotless fields loses this stop.
func TestFunctionConstructorUnionFieldStops(test *testing.T) {
	test.Parallel()
	source := functionConstructorFlagProgram("interface S { kind: number; flag: string | number }",
		"    this.kind = kind;\n    this.flag = kind;", "console.log(String(value.kind));\n")
	requireFunctionConstructorFieldStop(test, source, "string | number")
}

// functionConstructorWrites admits the conditional write. windowLayout reserves the field
// Absent on allocation, so the checked read on the skipped path traps instead of printing false.
func TestFunctionConstructorMaybeBooleanOnePathWrite(test *testing.T) {
	test.Parallel()
	const source = `interface S { kind: number; flag: boolean | undefined }
interface Allocator { getConstructor(): new (kind: number, c: boolean) => S }
function F(this: S, kind: number, c: boolean): void {
    this.kind = kind;
    if (c) this.flag = true;
}
const allocator: Allocator = { getConstructor: () => F as any };
const skipped = new (allocator.getConstructor())(7, false);
console.log(String(skipped.flag));
const written = new (allocator.getConstructor())(7, true);
console.log(String(written.flag));
`
	path := writeAgreementSource(test, "main.ts", source)
	node := runAgreementNode(test, path)
	const want = "undefined\ntrue\n"
	if node.code != 0 || string(node.stdout) != want {
		test.Fatalf(
			"Node: exit %d stdout %q stderr %q, want exit 0 and stdout %q",
			node.code,
			node.stdout,
			node.stderr,
			want,
		)
	}
	program := lowerAgreementEntry(test, path)
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	backend := runAgreementNode(test, generated)
	const panicText = "adamic: panic: field read failed: skipped.flag is not initialized; expected boolean | undefined, found missing\n"
	test.Logf("JavaScript: exit %d stdout %q stderr %q", backend.code, backend.stdout, backend.stderr)
	if backend.code != 70 || len(backend.stdout) != 0 || string(backend.stderr) != panicText {
		test.Errorf(
			"JavaScript: exit %d stdout %q stderr %q, want exit 70, empty stdout and stderr %q",
			backend.code,
			backend.stdout,
			backend.stderr,
			panicText,
		)
	}
	code, out, errs := brandedNative(test, program)
	test.Logf("native: exit %d stdout %q stderr %q", code, out, errs)
	if code != 70 || out != "" || errs != panicText {
		test.Errorf(
			"native: exit %d stdout %q stderr %q, want exit 70, empty stdout and stderr %q",
			code,
			out,
			errs,
			panicText,
		)
	}
}

func requireFunctionConstructorFieldStop(test *testing.T, source, fieldType string) {
	test.Helper()
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	want := "a function constructor field of type " + fieldType
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || notYet.What != want {
		test.Fatalf("want NotYet %q, got %v", want, lowerSourceAsError)
	}
}
