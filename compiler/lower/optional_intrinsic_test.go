package lower

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/system-inc/adamic/compiler/ir"
)

func TestOptionalIntrinsicKeepsNullableStringRefusal(test *testing.T) {
	test.Parallel()
	for _, receiver := range []string{"string | null", "string | null | undefined"} {
		for _, method := range []string{"trim", "toUpperCase"} {
			source := fmt.Sprintf(
				"function text(value: %s): %s { return value; }\nconsole.log(`${text(null)?.%s()}`);",
				receiver,
				receiver,
				method,
			)
			_, lowerSourceError := lowerSource(test, source)
			var missing *NotYet
			if !errors.As(lowerSourceError, &missing) || missing.What != "a call through ?. (an optional call)" {
				test.Fatalf("%s %s: want unchanged optional-call refusal, got %v", receiver, method, lowerSourceError)
			}
		}
	}
}

func TestOptionalIntrinsicKeepsMaybeScalarRefusals(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ receiver, call, want string }{
		{"number", "toFixed(2)", "a call through ?. (an optional call)"},
		{
			"number",
			"toString()",
			"toString on a number | undefined (function source text and mixed value dispatch are not represented)",
		},
		{
			"boolean",
			"toString()",
			"toString on a boolean | undefined (function source text and mixed value dispatch are not represented)",
		},
	} {
		test.Run(probe.receiver+"_"+probe.call, func(test *testing.T) {
			test.Parallel()
			source := fmt.Sprintf(
				"function text(value: %s | undefined): string | undefined { return value?.%s; }\nconsole.log(`${text(undefined)}`);",
				probe.receiver,
				probe.call,
			)
			_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			var missing *NotYet
			if !errors.As(lowerSourceAsError, &missing) || missing.What != probe.want {
				test.Fatalf("want unchanged maybe-scalar refusal %q, got %v", probe.want, lowerSourceAsError)
			}
		})
	}
}

func TestOptionalIntrinsicBooleanPlainToStringLowers(test *testing.T) {
	test.Parallel()
	if _, lowerSourceAsError := lowerSourceAs(
		test,
		"function text(value: boolean): string { return value.toString(); }\nconsole.log(text(true));",
		".ts",
	); lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
}

func TestOptionalIntrinsicArgumentsAgreeWithNode(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"delete", "foreach", "effects", "result"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile("../../internal/oracle/testdata/library_optional_receiver_" + name + ".a")
			if readError != nil {
				test.Fatal(readError)
			}
			lowersAndAgreesWithNode(test, string(source))
		})
	}
}

// A spread argument and an optional call of the library method keep optionalCall's stop. A chain read on
// past the call lowers under optionalChain's one guard (#cdpxjmb): property and call, and in TypeScript
// non_null_property, whose ! .a still refuses; and optional_property's second ?. owns its guard around
// Set.add's result, whose ?.size is number | undefined (#8zcm7g4). The oracle's
// testdata/optional_chain/size.a holds the add rows to Node.
func TestOptionalIntrinsicArgumentBoundariesRefuse(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"property", "optional_property", "non_null_property", "call", "spread", "function"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile("../../internal/oracle/testdata/optional_receiver_refused/" + name + ".a")
			if readError != nil {
				test.Fatal(readError)
			}
			_, lowerSourceError := lowerSource(test, string(source))
			var refused *NotYet
			switch name {
			case "property", "optional_property", "call":
				if lowerSourceError != nil {
					test.Fatalf("want it lowered under the chain's guard, got %v", lowerSourceError)
				}
			case "non_null_property":
				var assertion *Refused
				if !errors.As(lowerSourceError, &assertion) || assertion.What != "the non-null assertion !" {
					test.Fatalf("want the non-null assertion refusal, got %v", lowerSourceError)
				}
				// TypeScript admits !, which runs inside the chain's guard.
				if _, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(
					test,
					string(source),
				); lowerTypeScriptAssertionSourceError != nil {
					test.Fatalf(
						"want the chain through ! lowered under its guard, got %v",
						lowerTypeScriptAssertionSourceError,
					)
				}
			default:
				if !errors.As(lowerSourceError, &refused) || (refused.What != "a call through ?. (an optional call)" &&
					refused.What != "an optional chain longer than one step") {
					test.Fatalf("want optional call/chain refusal, got %v", lowerSourceError)
				}
			}
		})
	}
}

// Library calls have ?. only on the receiver; optional declared methods have it
// on the call. Neither handler may take the other's shape before optionalCall.
// Output alone cannot identify the dispatcher; IR counts pin both call protocols.
func TestOptionalIntrinsicAndDeclaredMethodDispatch(test *testing.T) {
	test.Parallel()
	const source = `interface Runner { run?(value: string): void; }
function library(receiver: Set<string> | undefined): void { receiver?.delete('x'); }
function declared(receiver: Runner | undefined): void { receiver?.run?.('called'); }
const entries = new Set<string>();
entries.add('x');
library(entries);
library(undefined);
console.log(String(entries.has('x')));
declared({ run: (value: string): void => console.log(value) });
declared(undefined);
declared({});
`
	program, lowerSourceError := lowerSource(test, source)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	deletes := 0
	visit := func(node any) bool {
		if _, ok := node.(ir.MapDelete); ok {
			deletes++
		}
		return true
	}
	walk(program.Main, visit)
	for _, function := range program.Functions {
		walk(function.Body, visit)
	}
	if deletes != 1 || optionalCalls(program) != 1 {
		test.Fatalf(
			"want one library deletion and one optional declared-method call, got %d and %d",
			deletes,
			optionalCalls(program),
		)
	}
	lowersAndAgreesWithNode(test, source)
}
