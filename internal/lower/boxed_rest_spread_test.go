package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

func TestBoxedRestSpreadMustStartInRest(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.ts")
	source := `type A = number | string;
const arr: A[] = [1, "two"];
function target(first: A, ...rest: A[]): void {}
target(0, ...arr);
`
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		test.Fatal(err)
	}
	program, err := load.Load([]string{path})
	if err != nil {
		test.Fatal(err)
	}
	file := program.Files()[0]
	typeChecker, release := program.Checker(context.Background(), file)
	defer release()
	lower := lowering{program: program, checker: typeChecker}
	lower.result = &ir.Program{Functions: []ir.Function{{Parameters: []int{0, 1}, RestElement: ir.Union}}}
	var visit ast.Visitor
	checked := false
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindCallExpression {
			call := node.AsCallExpression()
			operand := call.Arguments.Nodes[1].AsSpreadElement().Expression
			element := lower.elementTypeOfArray(typeChecker.GetTypeAtLocation(operand))
			if !lower.boxedRestSpread(call, 0, 1, element) {
				test.Fatal("spread after the fixed position should be admitted")
			}
			call.Arguments.Nodes[0], call.Arguments.Nodes[1] = call.Arguments.Nodes[1], call.Arguments.Nodes[0]
			defer func() {
				call.Arguments.Nodes[0], call.Arguments.Nodes[1] = call.Arguments.Nodes[1], call.Arguments.Nodes[0]
			}()
			if lower.boxedRestSpread(call, 0, 0, element) {
				test.Fatal("spread into the fixed position was admitted")
			}
			checked = true
		}
		return node.ForEachChild(visit)
	}
	file.Node.ForEachChild(visit)
	if !checked {
		test.Fatal("missing probe call")
	}
}

func TestBoxedRestSpreadKeepsExistingStops(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name, reason string
		refused      bool
	}{
		{"p7-tuple", "a call spreading something other than an array", false},
		{"p8", "a call spreading elements that cannot be packed", false},
		{"x10", "a call spreading elements that cannot be packed", false},
		{"x11", "a call spreading elements that cannot be packed", false},
		{"x12", "a call spreading elements that cannot be packed", false},
		{"x13", "a call spreading elements that cannot be packed", false},
		{"23-subclass", "a value of type Derived, a type with an index signature that isn't a string record", false},
		{"23-subclass-construction", "a computed class base; name the base class directly", false},
		{"23-iterator-write", "inherited library member prototype read as an own field", true},
		{"23-own-iterator-write", "inherited library member iterator read as an own field", true},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			source, err := os.ReadFile(
				filepath.Join("..", "oracle", "testdata", "boxed_rest_spread", testCase.name+".a"),
			)
			if err != nil {
				test.Fatal(err)
			}
			_, err = lowerSource(test, string(source))
			if testCase.refused {
				var stop *Refused
				if !errors.As(err, &stop) || !strings.HasPrefix(stop.What, testCase.reason) {
					test.Fatalf("got %v, want Refused %q", err, testCase.reason)
				}
				return
			}
			var stop *NotYet
			if !errors.As(err, &stop) || stop.What != testCase.reason {
				test.Fatalf("got %v, want NotYet %q", err, testCase.reason)
			}
		})
	}
}

func TestBoxedRestSpreadKeepsOneOperand(test *testing.T) {
	test.Parallel()
	program, err := lowerSource(test, `type A = number | string;
function operand(): A[] { return [1, "two"]; }
function target(...rest: A[]): string { return String(rest.length); }
console.log(target("start", ...operand(), "end"));
`)
	if err != nil {
		test.Fatal(err)
	}
	for _, statement := range program.Main {
		line, ok := statement.(ir.WriteLine)
		if !ok {
			continue
		}
		call, ok := line.Value.(ir.Call)
		if !ok || program.Functions[call.Function].Name != "target" ||
			len(call.Arguments) != 3 || len(call.Spread) != 3 ||
			call.Spread[0] || !call.Spread[1] || call.Spread[2] {
			test.Fatalf("expected a single spread in argument position 1, got %#v", line.Value)
		}
		spread, ok := call.Arguments[1].(ir.Call)
		if !ok || program.Functions[spread.Function].Name != "operand" {
			test.Fatalf("expected the operand call exactly at the spread, got %#v", call.Arguments[1])
		}
		return
	}
	test.Fatal("target call missing")
}

func TestBoxedRestSpreadKeepsBrandedStops(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"b01.ts", "b02.ts"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			source, err := os.ReadFile(filepath.Join("..", "oracle", "testdata", "boxed_rest_spread", name))
			if err != nil {
				test.Fatal(err)
			}
			if name == "b02.ts" {
				path := writeAgreementSource(test, "main.ts", string(source))
				_, err = load.Load([]string{path})
				const want = "error TS2741: Property '\" __sortedArrayBrand\"' is missing in type '(string | number)[]' but required in type 'SortedArray<string | number>'."
				if err == nil || !strings.Contains(err.Error(), "main.ts:8:8: "+want) {
					test.Fatalf("got %v, want TS2741 at the branded rest spread", err)
				}
				return
			}
			_, err = lowerSourceAs(test, string(source), ".ts")
			var gap *NotYet
			if !errors.As(err, &gap) ||
				gap.What != "a call spreading elements that cannot be packed" ||
				!strings.HasSuffix(gap.Where, "main.ts:8:8") {
				test.Fatalf("got %v, want the existing NotYet at the branded operand", err)
			}
		})
	}
}

func TestBoxedRestSpreadRejectsBrandedRestLayout(test *testing.T) {
	test.Parallel()
	// The checker rejects a plain array at the branded rest call. Resolve
	// the signature through any and give the helper the typed union directly.
	source := brandMintPrelude + `declare const spread: any;
function target(...rest: SortedArray<number | string>): void {}
target(...spread);
`
	path := writeAgreementSource(test, "main.ts", source)
	program, err := load.Load([]string{path})
	if err != nil {
		test.Fatal(err)
	}
	file := program.Files()[0]
	typeChecker, release := program.Checker(context.Background(), file)
	defer release()
	lower := lowering{program: program, checker: typeChecker, result: &ir.Program{
		Functions: []ir.Function{{Parameters: []int{0}, RestElement: ir.Union}},
	}}
	for _, statement := range file.Statements.Nodes {
		if statement.Kind != ast.KindExpressionStatement {
			continue
		}
		call := statement.AsExpressionStatement().Expression.AsCallExpression()
		signature := typeChecker.GetResolvedSignature(call.AsNode())
		if signature == nil || !signature.HasRestParameter() || signature.Declaration().Body() == nil {
			test.Fatal("branded rest signature did not resolve to the declaration")
		}
		rest := typeChecker.GetTypeOfSymbol(signature.Parameters()[0])
		element := lower.elementTypeOfArray(rest)
		if !lower.isArrayType(rest) || lower.unbranded(rest) == rest || element == nil {
			test.Fatal("rest is missing the phantom array brand")
		}
		if held, known := lower.representation(element); !known || held != ir.Union {
			test.Fatal("branded array does not hold a boxed union")
		}
		if lower.boxedRestSpread(call, 0, 0, element) {
			test.Fatal("spread into a phantom branded rest was admitted")
		}
		return
	}
	test.Fatal("missing probe call")
}

func TestBoxedRestSpreadDefersToASetSlot(test *testing.T) {
	test.Parallel()
	source := `type A = number | string;
const arr: A[] = [1, "two"];
function target(first: A, ...rest: A[]): void {}
target(0, ...arr);
`
	path := writeAgreementSource(test, "main.ts", source)
	program, err := load.Load([]string{path})
	if err != nil {
		test.Fatal(err)
	}
	file := program.Files()[0]
	typeChecker, release := program.Checker(context.Background(), file)
	defer release()
	for _, statement := range file.Statements.Nodes {
		if statement.Kind != ast.KindExpressionStatement {
			continue
		}
		call := statement.AsExpressionStatement().Expression.AsCallExpression()
		spread := call.Arguments.Nodes[1]
		operand := spread.AsSpreadElement().Expression
		array := typeChecker.GetTypeAtLocation(operand)
		check := func(node *ast.Node) bool {
			lower := lowering{program: program, checker: typeChecker, result: &ir.Program{
				Functions: []ir.Function{{Parameters: []int{0, 1}, RestElement: ir.Union}},
			}}
			if node != nil {
				lower.keepSlot(node, array)
			}
			return lower.boxedRestSpread(call, 0, 1, lower.elementTypeOfArray(array))
		}
		if !check(nil) {
			test.Fatal("spread with no caller slot was refused")
		}
		if check(spread) {
			test.Fatal("spread with a caller slot on its argument was admitted")
		}
		if check(operand) {
			test.Fatal("spread with a caller slot on its operand was admitted")
		}
		return
	}
	test.Fatal("missing probe call")
}
