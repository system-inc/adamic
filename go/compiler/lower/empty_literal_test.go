package lower

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func TestNestedEmptyArrayElementKinds(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source string
		kind         ir.Type
	}{
		{"first", `const cases = [[], [1]];`, ir.Number},
		{"last", `const cases = [[1], []];`, ir.Number},
		{"typed", `const cases: number[][] = [[]];`, ir.Number},
		{"strings", `const cases = [[], ['text']];`, ir.String},
		{"objects", `const cases = [[{ text: 'text' }], []];`, ir.Object},
		{"union", `const cases: (number[] | string[])[] = [[]];`, ir.Number},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceError := lowerSource(test, probe.source)
			if lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
			declared, isDeclare := program.Main[0].(ir.Declare)
			if !isDeclare {
				test.Fatalf("main's first statement is a %T, want the declaration of cases", program.Main[0])
			}
			outer, isLiteral := declared.Value.(ir.ArrayLiteral)
			if !isLiteral {
				test.Fatalf("cases is declared as a %T, want an array literal", declared.Value)
			}
			found := false
			for _, value := range outer.Elements {
				literal, isElementLiteral := value.(ir.ArrayLiteral)
				if !isElementLiteral {
					test.Fatalf("an element of cases is a %T, want an array literal", value)
				}
				if len(literal.Elements) == 0 {
					found = true
					if literal.Element != probe.kind && !(probe.name == "union" && literal.Element == ir.String) {
						test.Fatalf("empty element kind %v, want %v", literal.Element, probe.kind)
					}
				}
			}
			if !found {
				test.Fatal("empty literal absent")
			}
		})
	}
}

func TestEmptyLiteralGenericReturnUsesSamePath(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(test, `function empty<T>(): T[] { return [] as T[]; }
interface Item { readonly text: string; }
empty<number>(); empty<Item>();`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	kinds := map[ir.Type]int{}
	for _, function := range program.Functions {
		returned, isReturn := function.Body[0].(ir.Return)
		if !isReturn {
			test.Fatalf("%s's first statement is a %T, want its return", function.Name, function.Body[0])
		}
		literal, isLiteral := returned.Value.(ir.ArrayLiteral)
		if !isLiteral {
			test.Fatalf("%s returns a %T, want an array literal", function.Name, returned.Value)
		}
		kinds[literal.Element]++
	}
	if kinds[ir.Number] != 1 || kinds[ir.Object] != 1 || len(kinds) != 2 {
		test.Fatalf("generic empty kinds: %v", kinds)
	}
}
