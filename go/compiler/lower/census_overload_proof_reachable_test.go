package lower

import (
	"errors"
	"strings"
	"testing"
)

// tsc's getSupportedExtensions (utilities.ts:9993) casts an extension inside a callback past its first
// return. Overload 1's caller passes no extra extensions, so no path under its parameters reaches the
// cast, and the body proof reads only what a path reaches (#z5d0jye step 2b, Correctness's census of
// step 2). Mutant: censusReturnProof walking statements no path reaches, and the declaration is refused.
func TestOverloadProofSkipsCodeNoPathReaches(test *testing.T) {
	test.Parallel()
	source := `type Extension = ".ts" | ".js";
const tsExtensions: readonly (readonly Extension[])[] = [[".ts"]];
const allExtensions: readonly (readonly Extension[])[] = [[".ts"], [".js"]];
interface Options { readonly allowJs?: boolean }
interface Extra { readonly extension: string }
function supported(options?: Options): readonly (readonly Extension[])[];
function supported(options?: Options, extra?: readonly Extra[]): readonly (readonly string[])[];
function supported(options?: Options, extra?: readonly Extra[]): readonly (readonly string[])[] {
    const needJs = options !== undefined && options.allowJs === true;
    if (!extra || extra.length === 0) {
        return needJs ? allExtensions : tsExtensions;
    }
    return extra.map(x => [x.extension as string]);
}
const all: readonly (readonly Extension[])[] = supported({ allowJs: true });
console.log(String(all.length));
console.log(String(supported(undefined, [{ extension: ".vue" }]).length));
`
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "2\n1\n" {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; want 2 and 1, as Node prints", code, stdout, stderr)
	}
}

// A cast in a statement a path does reach still stops the proof, wherever it could type a value the
// proof reads. This one is an upcast, which the unchecked-cast rule admits, so only the proof's rule can
// refuse it; the return reads no property (which the proof counts as a possible getter), so with that rule
// dropped the body proves. The promise is an
// array, which no call-site check serves. Mutant: the reached-statement cast test dropped, and the
// declaration is accepted. Since #4czdn4q the body lowers before the call and another rule stops there
// first, so this reads the census's verdict (overloadVerdictOf), and the program still stops.
func TestOverloadProofRefusesACastAPathReaches(test *testing.T) {
	test.Parallel()
	source := `function numbers(xs: readonly (string | number)[]): readonly number[];
function numbers(xs: readonly (string | number)[]): readonly (string | number)[];
function numbers(xs: readonly (string | number)[]): readonly (string | number)[] { const ys = xs as readonly (string | number)[]; return [ys === xs ? 0 : 1]; }
console.log(String(numbers([1]).length));
`
	overloadVerdictRefused(test, source, ".ts", "numbers", 1, "overload 1 of numbers result")
}

// The unreached judgment on its own, with no cast (Lower's should on 91d05030): a loop, a statement kind
// the proof doesn't walk, sits in a branch whose test narrows the parameter to never under overload 1, so
// the declaration is proven; the same loop where a path reaches it refuses. In .a, where a literal promise
// has no call-site check. Mutant: unreached statements walked, and the first program is refused.
const overloadUnreachedLoopShape = `function one(x: number): 1;
function one(x: number | string): number;
function one(x: number | string): number {
    BEFORE
    if (x === "s") {
        let n = 0;
        for (let i = 0; i < 2; i++) { n = n + i; }
        return n;
    }
    return 1;
}
console.log(String(one(3)));
`

func TestOverloadProofSkipsAnUnreachedLoop(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, strings.Replace(overloadUnreachedLoopShape, "BEFORE", "", 1), ".a")
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "1\n" {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; want 1, as Node prints", code, stdout, stderr)
	}
}

func TestOverloadProofRefusesAReachedLoop(test *testing.T) {
	test.Parallel()
	source := strings.Replace(overloadUnreachedLoopShape, "BEFORE", "for (let i = 0; i < 2; i++) { }", 1)
	_, lowerSourceAsError := lowerSourceAs(test, source, ".a")
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) ||
		!strings.Contains(refused.What, "overload 1 of one result 1 cannot be served") {
		test.Fatalf("want overload 1 of one refused, got %v", lowerSourceAsError)
	}
}
