package lower

import (
	"context"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// toPrimitiveHelper is the program's to_string_hint, which every String of an unknown calls.
func toPrimitiveHelper(test *testing.T, program *ir.Program) ir.Function {
	test.Helper()
	for _, function := range program.Functions {
		if function.Name == "to_string_hint" {
			return function
		}
	}
	test.Fatal("no to_string_hint in a program that converts an unknown to a string")
	return ir.Function{}
}

// The closed world (Adamic's ruling on #09dvwny): every non-static class the program makes has an arm,
// so a class's object reaching an unknown is never a gap, whichever classes reach one. A base, a
// subclass, a generic class's two instantiations, a class with a static side, one that never reaches
// an unknown, and an object literal with a getter, which is a class of its own. Mutant: a class left
// out of instanceToString's arms, which this names.
func TestToPrimitiveCoversEveryClass(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(test, `class Base {
	toString(): string {
		return 'base';
	}
}
class Derived extends Base {
	readonly size = 1;
}
class Box<T> {
	constructor(readonly value: T) {}
}
class Counter {
	static count = 0;
	increment(): number {
		return Counter.count + 1;
	}
}
class Unseen {
	readonly flag = true;
}
const accessor = { get area(): number { return 2; } };
function show(value: unknown): void {
	console.log(String(value));
}
show(new Base());
show(new Derived());
show(new Box<number>(1));
show(new Box<string>('a'));
console.log(String(new Counter().increment()));
console.log(String(new Unseen().flag));
console.log(String(accessor.area));
`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	covered := map[int]bool{}
	walk(toPrimitiveHelper(test, program).Body, func(node any) bool {
		if test, ok := node.(ir.InstanceOf); ok && test.Exact {
			covered[test.Class] = true
		}
		return true
	})
	instances, statics := 0, 0
	for index, class := range program.Classes {
		if class.Static {
			statics++
			continue
		}
		instances++
		if !covered[index+1] {
			test.Errorf("class %d (%s) has no arm in to_string_hint", index+1, class.Name)
		}
	}
	// The program's own shape, so the test can't pass on a program with fewer classes than it names.
	if instances < 7 || statics == 0 {
		test.Fatalf(
			"want at least seven classes an object can have and a static side, got %d and %d",
			instances,
			statics,
		)
	}
}

// A toString or valueOf field a base class declares is an own field of every subclass's object, which
// Node reads before any method (Lower's should on #09dvwny), so a subclass's arm stops as its base's
// does, never calling an inherited method or answering "[object Object]". It holds because a subclass's
// Fields begin with its base's (lowering_class.go's instantiate). A field stops only where the hint's order reaches
// it (#1rxjj3m, Language's p18): under String's hint Base's and Derived's toString field stops, while
// Valued answers "[object Object]" and Below calls its method, as Node does, never reading the valueOf
// field; under addition's default hint the valueOf field is read first, so all four stop. Mutant:
// classToString reading only the class's own fields, from OwnStart, so Derived's string arm answers
// "[object Object]".
func TestToPrimitiveInheritedFieldStops(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(test, `class Base {
	toString = (): string => 'field';
}
class Derived extends Base {}
class Valued {
	valueOf = (): number => 2;
}
class Below extends Valued {
	toString(): string {
		return 'method';
	}
}
function show(value: unknown): void {
	console.log(String(value));
}
show(new Base());
show(new Derived());
show(new Below());
`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	want := "converting an object whose class has a toString or valueOf field to a string is not yet lowered"
	// The class arms sit inside the instance kind's branch, so they're found at any depth.
	arms := map[string][2]string{}
	walk(toPrimitiveHelper(test, program).Body, func(node any) bool {
		branch, ok := node.(ir.If)
		if !ok {
			return true
		}
		test, ok := branch.Condition.(ir.InstanceOf)
		if !ok || !test.Exact {
			return true
		}
		name := program.Classes[test.Class-1].Name
		arms[name] = [2]string{}
		// Each arm is one If on the hint: Then is addition's default hint, Else the string hint.
		if len(branch.Then) == 1 {
			if hinted, ok := branch.Then[0].(ir.If); ok {
				stopOf := func(body []ir.Statement) string {
					if len(body) == 1 {
						if panicked, ok := body[0].(ir.Panic); ok {
							if text, ok := panicked.Message.(ir.StringConstant); ok {
								return program.Strings[text.Index]
							}
						}
					}
					return ""
				}
				arms[name] = [2]string{stopOf(hinted.Then), stopOf(hinted.Else)}
			}
		}
		return true
	})
	for _, row := range []struct {
		name       string
		stringStop bool
	}{{"Base", true}, {"Derived", true}, {"Valued", false}, {"Below", false}} {
		got, found := arms[row.name]
		if !found {
			test.Errorf("no arm for %s", row.name)
			continue
		}
		if got[0] != want {
			test.Errorf("%s's default-hint arm stops with %q, want %q", row.name, got[0], want)
		}
		if wantString := map[bool]string{true: want, false: ""}[row.stringStop]; got[1] != wantString {
			test.Errorf("%s's string-hint arm stops with %q, want %q", row.name, got[1], wantString)
		}
	}
}

// The arms no program reaches yet: unknownView refuses a function, a Map, a Set and a tuple where one
// flows into an unknown, so each is held by the helper's shape, a loud stop naming the kind as not yet,
// rather than by a program beside Node. The static class arm is reachable, and is held beside Node too
// (go/tests/oracle's TestToPrimitiveStopsAlikeOnBothBackends); the array arm joins
// (TestToPrimitiveArrayJoinLetsGoInFinally).
func TestToPrimitiveUnreachableArmsStop(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(
		test,
		"function show(value: unknown): void {\n\tconsole.log(String(value));\n}\nshow(1);\n",
	)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	arms := map[int][]ir.Statement{}
	body := toPrimitiveHelper(test, program).Body
	for _, statement := range body {
		branch, ok := statement.(ir.If)
		if !ok {
			continue
		}
		if test, ok := branch.Condition.(ir.Binary); ok && test.Operator == ir.Equal {
			if number, ok := test.Right.(ir.NumberConstant); ok {
				arms[int(number.Value)] = branch.Then
			}
		}
	}
	stop := func(statements []ir.Statement) string {
		if len(statements) != 1 {
			return ""
		}
		panicked, ok := statements[0].(ir.Panic)
		if !ok {
			return ""
		}
		text, ok := panicked.Message.(ir.StringConstant)
		if !ok {
			return ""
		}
		return program.Strings[text.Index]
	}
	for kind, what := range map[int]string{
		ir.UnknownFunction:    "a function",
		ir.UnknownCollection:  "a Map or a Set",
		ir.UnknownTypedArray:  "a typed array",
		ir.UnknownStaticClass: "a class object",
	} {
		if got, want := stop(arms[kind]), "converting "+what+" to a string is not yet lowered"; got != want {
			test.Errorf("kind %d's arm stops with %q, want %q", kind, got, want)
		}
	}
	if len(body) < 2 || !strings.Contains(stop(body[len(body)-2:len(body)-1]), "a value of this kind") {
		test.Errorf("want the helper to end in a stop for every other kind")
	}
}

// The array arm's join stack (Compiler's must on #09dvwny): an array of only scalars stops, named,
// before anything is pushed, JoinEnter is asked before the join, and the one JoinLeave is the finally of
// the try around the loop, so a throw from an element's toString lets the array go. go/tests/oracle's
// arrays.a holds the same beside Node; this names the shape. Mutants: JoinLeave moved after the try,
// and JoinEnter dropped.
func TestToPrimitiveArrayJoinLetsGoInFinally(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(
		test,
		"function show(value: unknown): void {\n\tconsole.log(String(value));\n}\nshow(['a']);\n",
	)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	var arm []ir.Statement
	for _, statement := range toPrimitiveHelper(test, program).Body {
		branch, ok := statement.(ir.If)
		if !ok {
			continue
		}
		if test, ok := branch.Condition.(ir.Binary); ok && test.Operator == ir.Equal {
			if number, ok := test.Right.(ir.NumberConstant); ok && int(number.Value) == ir.UnknownArray {
				arm = branch.Then
			}
		}
	}
	if len(arm) < 3 {
		test.Fatalf("want the array arm's scalar stop, its JoinEnter and its join, got %d statements", len(arm))
	}
	scalars, ok := arm[0].(ir.If)
	if _, tested := scalars.Condition.(ir.ArrayOfScalars); !ok || !tested || len(scalars.Then) != 1 {
		test.Fatalf("want the arm to stop first on an array of only scalars, got %#v", arm[0])
	}
	named := ""
	if panicked, ok := scalars.Then[0].(ir.Panic); ok {
		if text, ok := panicked.Message.(ir.StringConstant); ok {
			named = program.Strings[text.Index]
		}
	}
	if want := "converting an array of only numbers, booleans, null or undefined to a " +
		"string is not yet lowered"; named != want {
		test.Errorf("want the scalar stop %q, got %q", want, named)
	}
	entered, leaves, finallyLeaves := false, 0, 0
	walk(arm, func(node any) bool {
		switch node := node.(type) {
		case ir.JoinEnter:
			entered = true
		case ir.JoinLeave:
			leaves++
		case ir.Try:
			if node.HasFinally && len(node.Finally) == 1 {
				if evaluated, ok := node.Finally[0].(ir.Evaluate); ok {
					if _, leaving := evaluated.Value.(ir.JoinLeave); leaving {
						finallyLeaves++
					}
				}
			}
		}
		return true
	})
	if !entered {
		test.Errorf("want the arm to ask JoinEnter before it joins")
	}
	if leaves != 1 || finallyLeaves != 1 {
		test.Errorf(
			"want one JoinLeave, the finally of the join's try, got %d, %d of them a finally",
			leaves,
			finallyLeaves,
		)
	}
}

// Language's probes over unknown[] (tp_probes.ts on #09dvwny), as written: each refuses at compile
// time, alike on both backends, where Node prints a,b,|a,b, b,a,|b,a,| and a,,,b|a,,,b|. The first,
// ["a"] into unknown[], stops at the narrower-literal refusal (object.go) before its storage is asked;
// the second, a mixed literal, at unknown[]'s erased element storage. go/tests/oracle's probes.a holds
// the same arrays of Item beside Node. The day either refusal lifts, this goes red, and the probe
// joins probes.a or meets the next refusal, named.
func TestToPrimitiveProbesOfUnknownArrays(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ source, refusal string }{
		{
			"function show(v: unknown): string { return String(v) + \"|\" + `${v}`; }\nconst a: unknown[] = [\"a\"];\nconst b: unknown[] = [\"b\", a];\na.push(b);\nconsole.log(show(a) + \" \" + show(b));\n",
			"union-typed array built from a narrower literal",
		},
		{
			"function show(v: unknown): string { return String(v) + \"|\" + `${v}`; }\nconst arr: unknown[] = [\"a\", null, undefined, \"b\"];\nconsole.log(show(arr));\n",
			"an array of unknown with erased element storage",
		},
	} {
		_, lowerSourceError := lowerSource(test, probe.source)
		if lowerSourceError == nil || !strings.Contains(lowerSourceError.Error(), probe.refusal) {
			test.Errorf("want %q, got %v: %q", probe.refusal, lowerSourceError, probe.source)
		}
	}
}

// String(symbol) is "Symbol(d)" and a template of one throws, so the two forms part at a symbol, and a
// bigint would be "1" in both. Neither has a representation, so neither reaches an unknown, which is
// why to_string_hint serves String and a template alike. The day one does, this goes red, and the
// helper needs the two forms apart.
func TestToPrimitiveSymbolAndBigIntReachNoUnknown(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"const value: unknown = Symbol('d');\nconsole.log(String(value));\n",
		"const value: unknown = Symbol('d');\nconsole.log(`${value}`);\n",
		"const value: unknown = 1n;\nconsole.log(String(value));\n",
	} {
		checked, stop := load.Load([]string{writeAgreementSource(test, "main.a", source)})
		if stop == nil {
			_, stop = Lower(context.Background(), checked)
		}
		if stop == nil {
			test.Errorf("a symbol or a bigint reached an unknown, where String and a template part: %q", source)
		}
	}
}
