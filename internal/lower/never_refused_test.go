package lower

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/load"
)

func TestNeverConstructsAreRefused(test *testing.T) {
	test.Parallel()
	for _, extension := range []string{".a", ".ts"} {
		for _, probe := range []struct{ name, source, what string }{
			{"any", `const x: any = 1; console.log(x);`, "a value of type any: any has no proven type"},
			{"eval", `eval("1 + 1");`, "reading the global eval: a native binary has no compiler at runtime"},
			{
				"new_function",
				`const f = new Function("return 1");`,
				"constructing a function with the global Function: a native binary has no compiler at runtime",
			},
			{
				"new_function_statement",
				`new Function("return 1");`,
				"constructing a function with the global Function: a native binary has no compiler at runtime",
			},
			{
				"function_call",
				`Function("return 1");`,
				"constructing a function with the global Function: a native binary has no compiler at runtime",
			},
			{
				"array_length",
				`const xs: number[] = [1, 2]; xs.length = 1;`,
				"assigning a non-tuple array's length: array writes must preserve its existing indices",
			},
		} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
				var refused *Refused
				if !errors.As(lowerSourceAsError, &refused) || refused.What != probe.what || refused.Fix == "" {
					test.Fatalf("Never construct must be Refused with its fix: %v", lowerSourceAsError)
				}
			})
		}
	}
}

func TestNeverArrayLengthWriteForms(test *testing.T) {
	test.Parallel()
	for _, receiver := range []string{"number[]", "Array<number>", "number[] | string[]"} {
		for _, write := range []string{
			"xs.length = 1",
			"xs.length += 1",
			"xs.length -= 1",
			"xs.length *= 2",
			"xs.length ||= 1",
			"xs.length++",
			"++xs.length",
			"xs.length--",
			"--xs.length",
		} {
			test.Run(receiver+write, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(
					test,
					fmt.Sprintf("function resize(xs: %s): void { %s; }", receiver, write),
					".ts",
				)
				var refused *Refused
				if !errors.As(lowerSourceAsError, &refused) ||
					!strings.HasPrefix(refused.What, "assigning a non-tuple array's length") {
					test.Fatalf("array length write must be Refused: %v", lowerSourceAsError)
				}
			})
		}
	}
}

func TestNeverConstructControlsStillLower(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		`const user = { eval(x: number): number { return x; } }; console.log(String(user.eval(1)));`,
		`export {}; class Function { value: number = 1; } console.log(String(new Function().value));`,
		`const x = { length: 2 }; x.length = 1; console.log(String(x.length));`,
		`class Sized { length: number = 2; } const x = new Sized(); x.length++; console.log(String(x.length));`,
		`const xs: [number, number] = [1, 2]; xs.length = 2; console.log(String(xs.length));`,
		`const x: unknown = 1; if (typeof x === "number") console.log(String(x));`,
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(source+extension, func(test *testing.T) {
				test.Parallel()
				if _, lowerSourceAsError := lowerSourceAs(test, source, extension); lowerSourceAsError != nil {
					test.Fatal(lowerSourceAsError)
				}
			})
		}
	}
}

func TestNeverControlsKeepCheckerDiagnostics(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ source, code string }{
		{`export {}; function eval(x: number): number { return x; }`, "TS1215"},
		{`const xs: [number,number] = [1,2]; xs.length = 1;`, "TS2322"},
		{`const xs: readonly number[] = [1,2]; xs.length = 1;`, "TS2540"},
		{`const xs = new Uint8Array(2); xs.length = 1;`, "TS2540"},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.code+extension+probe.source, func(test *testing.T) {
				test.Parallel()
				_, loadError := load.Load([]string{writeAgreementSource(test, "main"+extension, probe.source)})
				var checked *load.CheckError
				if !errors.As(loadError, &checked) || !strings.Contains(loadError.Error(), probe.code) {
					test.Fatalf("keep checker diagnostic %s: %v", probe.code, loadError)
				}
			})
		}
	}
}

type neverRefusalMutant struct{ name, what, filter string }

var neverRefusalMutants = []neverRefusalMutant{
	{"any", "a value of type any: any has no proven type", "any"},
	{"eval", "reading the global eval: a native binary has no compiler at runtime", "eval"},
	{
		"function",
		"constructing a function with the global Function: a native binary has no compiler at runtime",
		"new_function|function_call",
	},
	{"array", "assigning a non-tuple array's length: array writes must preserve its existing indices", "array_length"},
}

func neverRefusalMutantBinary(test testing.TB, probe neverRefusalMutant) string {
	test.Helper()
	// The refusal's return is a statement of its function's body, or of an if's for eval and Function, a tab
	// deeper.
	indent := "\t"
	if probe.name == "eval" || probe.name == "function" {
		indent = "\t\t"
	}
	before := "return &Refused{\n" + indent + "\tWhere: lowering.program.Where(node),\n" + indent + "\tWhat:  \"" +
		probe.what + "\",\n" + indent + "\tFix:  "
	fixes := map[string]string{
		"any":      "type it unknown and narrow it where it's read, or give it its real type",
		"eval":     "parse the input with decodeJson<T>, or call the function directly",
		"function": "write a function or closure directly",
		"array":    "build a new array with slice, or use push, pop or splice",
	}
	where := "node"
	if probe.name == "array" {
		where = "target"
		before = strings.Replace(before, "Where(node)", "Where(target)", 1)
	}
	before += ` "` + fixes[probe.name] + "\",\n" + indent + "}"
	return build_cache.GoTestMutated(
		test,
		"",
		"never-"+probe.name+".test",
		"./internal/lower",
		nil,
		[]build_cache.Mutation{{
			File:   "internal/lower/lowering_never_refused.go",
			Before: before,
			After:  `return lowering.notYet(` + where + `, "` + probe.what + `")`,
		}},
	)
}

func TestProduct_NeverRefusalAnyMutant(test *testing.T) {
	test.Parallel()
	neverRefusalMutantBinary(test, neverRefusalMutants[0])
}
func TestProduct_NeverRefusalEvalMutant(test *testing.T) {
	test.Parallel()
	neverRefusalMutantBinary(test, neverRefusalMutants[1])
}
func TestProduct_NeverRefusalFunctionMutant(test *testing.T) {
	test.Parallel()
	neverRefusalMutantBinary(test, neverRefusalMutants[2])
}
func TestProduct_NeverRefusalArrayMutant(test *testing.T) {
	test.Parallel()
	neverRefusalMutantBinary(test, neverRefusalMutants[3])
}

func TestNeverRefusalMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, probe := range neverRefusalMutants {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			binary := neverRefusalMutantBinary(test, probe)
			timeoutContext, cancel := context.WithTimeout(test.Context(), 5*time.Minute)
			defer cancel()
			stdout, stderr, captureError := child_guard.Capture(timeoutContext, exec.CommandContext(
				timeoutContext,
				binary,
				"-test.run",
				"^TestNeverConstructsAreRefused$/^("+probe.filter+")",
				"-test.count=1",
				"-test.v",
			))
			var exited *exec.ExitError
			if !errors.As(captureError, &exited) ||
				exited.ExitCode() != 1 ||
				!strings.Contains(string(stdout), "Never construct must be Refused with its fix") {
				test.Fatalf(
					"refusal mutant must fail its pin: err=%v stdout=%s stderr=%s",
					captureError,
					stdout,
					stderr,
				)
			}
			test.Logf("%s mutant caught: %s", probe.name, stdout)
		})
	}
}

// These spellings stop before the Never property-write rule. Keep their existing
// representation gaps distinct from a refused non-tuple array .length write.
func TestNeverArrayLengthUnsupportedTargetsStayNotYet(test *testing.T) {
	test.Parallel()
	for _, extension := range []string{".a", ".ts"} {
		for _, probe := range []struct{ name, source, what string }{
			{"element_length", `const xs: number[] = [1, 2]; xs["length"] = 1;`, "an array index that isn't a number"},
			{
				"destructure_length",
				`const xs: number[] = [1, 2]; [xs.length] = [1];`,
				"assigning to a PropertyAccessExpression in a destructuring assignment",
			},
		} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
				var notYet *NotYet
				if !errors.As(lowerSourceAsError, &notYet) || notYet.What != probe.what {
					test.Fatalf("unsupported length target must keep NotYet %q: %v", probe.what, lowerSourceAsError)
				}
			})
		}
	}
}
