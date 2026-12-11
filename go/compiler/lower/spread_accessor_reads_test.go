package lower

import (
	"maps"
	"slices"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// spreadAccessorPrelude declares a view whose weight a program class may hold on its prototype.
const spreadAccessorPrelude = "interface Source { readonly label: string; readonly weight: number; }\n"

// spreadAccessorNames is every name a spread in the program may pass over as a program class's accessor, a
// setter-only one included, and never one a class or an object literal holds as a method, or an object
// literal holds as an accessor, since the run-time key read stops on those (#vjvcnnj head 3). A spread of a
// class instance's own type passes over nothing its copy's type claims, since the checker types that copy
// without the class's accessors (probe J-qy3z2fy), and a spread of a type parameter passes over every class
// its constraint admits. Mutant (spread_accessor_reads.mutants.md): setter-only names left out reds the
// setter row here and read_setter_typeof.ts in TestSpreadPrototypeField.
func TestSpreadAccessorNames(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source string
		want         []string
	}{
		{
			"a getter through a view",
			"class Sized { readonly label = \"t\"; get weight(): number { return 20; } }\nconst built: Source = new Sized();\nconst copy: Source = { ...built };\n",
			[]string{"weight"},
		},
		{
			"a setter-only name through a view",
			"class Sized { readonly label = \"t\"; set weight(value: number) {} }\nconst built: Source = new Sized();\nconst copy: Source = { ...built };\n",
			[]string{"weight"},
		},
		{
			"a class instance's own type",
			"class Sized { readonly label = \"t\"; get weight(): number { return 20; } }\nconst copy = { ...new Sized() };\n",
			nil,
		},
		{
			"no spread",
			"class Sized { readonly label = \"t\"; get weight(): number { return 20; } }\nconst built: Source = new Sized();\n",
			nil,
		},
		{
			"a name another class holds as a method",
			"class Sized { readonly label = \"t\"; get weight(): number { return 20; } }\nclass Scale { readonly label = \"s\"; weight(): number { return 1; } }\nconst built: Source = new Sized();\nconst copy: Source = { ...built };\n",
			nil,
		},
		{
			"a name an object literal holds as an accessor",
			"class Sized { readonly label = \"t\"; get weight(): number { return 20; } }\nconst literal: Source = { label: \"l\", get weight() { return 3; } };\nconst built: Source = new Sized();\nconst copy: Source = { ...built };\n",
			nil,
		},
		{
			"a type parameter's constraint",
			"class Sized { readonly label = \"t\"; get weight(): number { return 20; } }\nfunction copy<T extends Source>(source: T): T { return { ...source }; }\n",
			[]string{"weight"},
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			withAccessChecker(test, spreadAccessorPrelude+probe.source, func(lowering *lowering, _ []*ast.Node) {
				if got := slices.Sorted(maps.Keys(lowering.spreadAccessorNames())); !slices.Equal(got, probe.want) {
					test.Fatalf("spreadAccessorNames = %v, want %v", got, probe.want)
				}
			})
		})
	}
}

// A read by name answers whatever the receiver holds, so the read's union is narrowed to the field's type or
// undefined only after a test of its tag, and a slot of another kind stops loudly instead of being read as a
// number (Compiler's hold 1 on #vjvcnnj head 3). No program reaches that today: an `as unknown as` pair, a
// function's bivariant parameter, an array's covariance and a predicate's overload each stop at compile time
// on main (probes J-qy3z2fy, J-dx6zd0c, J-vqxgr9r), so the check is a backstop, and behavior can't observe
// it. This holds its shape: the read is Reflect's run-time key read of weight, and the helper it goes
// through panics unless typeof says number or the value is undefined, before its checked narrow to number |
// undefined. The panic speaks as every other checked read does (recordReadDeclared's), naming the read as
// written and the kind it wants, then the kind it found, typeof's word or null, which only the run time knows:
// "field read failed: copy.weight is not a number; expected number, found string". Mutant
// (spread_accessor_reads.mutants.md): the check dropped reds this test.
func TestSpreadAccessorReadChecksTheKind(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(
		test,
		spreadAccessorPrelude+
			"class Sized { readonly label = \"t\"; get weight(): number { return 20; } }\nconst built: Source = new Sized();\nconst copy: Source = { ...built };\nconsole.log(typeof copy.weight);\n",
		".ts",
	)
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	helper := slices.IndexFunc(
		program.Functions,
		func(function ir.Function) bool { return function.Name == "spread_accessor_read" },
	)
	if helper < 0 {
		test.Fatal("no spread_accessor_read helper: the read wasn't read by name")
	}
	function := program.Functions[helper]
	if !function.CheckedUnionNarrow || function.Returns != ir.MaybeNumber || len(function.Body) != 2 {
		test.Fatalf("the helper is %+v, want a checked narrow to number | undefined after one test", function)
	}
	tagTest, tested := function.Body[0].(ir.If)
	if !tested || len(tagTest.Then) != 1 {
		test.Fatalf("the helper's first statement is %#v, want the tag's test", function.Body[0])
	}
	stop, stops := tagTest.Then[0].(ir.Panic)
	message, joined := stop.Message.(ir.Concat)
	if !stops || !joined || len(message.Parts) != 2 {
		test.Fatalf("the test's arm is %#v, want a panic with the read's words and the kind it found", tagTest.Then[0])
	}
	const words = "field read failed: copy.weight is not a number; expected number, found "
	if start, constant := message.Parts[0].(ir.StringConstant); !constant || program.Strings[start.Index] != words {
		test.Fatalf("the panic's words start %#v, want %q", message.Parts[0], words)
	}
	foundWord, conditional := message.Parts[1].(ir.Conditional)
	_, nullTested := foundWord.Condition.(ir.IsNull)
	null, nullNamed := foundWord.WhenTrue.(ir.StringConstant)
	_, otherwise := foundWord.WhenNot.(ir.TypeOf)
	if !conditional ||
		!nullTested ||
		!nullNamed ||
		program.Strings[null.Index] != "null" ||
		!otherwise ||
		foundWord.Of != ir.String {
		test.Fatalf("the panic's found word is %#v, want null for null and typeof's word otherwise", message.Parts[1])
	}
	negated, not := tagTest.Condition.(ir.Unary)
	either, or := negated.Operand.(ir.Binary)
	kind, compared := either.Left.(ir.Binary)
	named, constant := kind.Right.(ir.StringConstant)
	_, typed := kind.Left.(ir.TypeOf)
	_, undefined := either.Right.(ir.IsUndefined)
	if !not ||
		negated.Operator != ir.Not ||
		!or ||
		either.Operator != ir.Or ||
		!compared ||
		!typed ||
		!constant ||
		program.Strings[named.Index] != "number" ||
		!undefined {
		test.Fatalf("the test is %#v, want typeof against number or undefined", tagTest.Condition)
	}
	found := false
	walk(program.Main, func(node any) bool {
		if call, ok := node.(ir.Call); ok && slices.Contains(program.CallTargets(call), helper) {
			read, keyed := call.Arguments[0].(ir.DynamicKeyedProperty)
			key, named := read.Key.(ir.StringConstant)
			found = keyed && read.Reflect && named && program.Strings[key.Index] == "weight"
		}
		return true
	})
	if !found {
		test.Fatal("the helper isn't called with Reflect's run-time key read of weight")
	}
}

// Only a read a stop would meet today is read by name, judged by its receiver's reach as the stops judge it
// (spreadAccessorReads): a plain literal's own weight read under typeof, in a program that also reads a spread's
// copy of Sized, keeps main's ir.Property, and the copy's read is the program's one run-time key read. Behavior
// can't tell the two roads apart for the literal, which both answer number (read_literal.ts agrees with Node in
// TestSpreadPrototypeField), so this holds the road. Mutant (spread_accessor_reads.mutants.md): spreadAccessorStops
// answering true for every read, the wide gate, reds this test.
func TestSpreadAccessorReadKeepsMainsRead(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(
		test,
		spreadAccessorPrelude+
			"class Sized { readonly label = \"t\"; get weight(): number { return 20; } }\nconst built: Source = new Sized();\nconst copy: Source = { ...built };\nconst plain: Source = { label: \"l\", weight: 3 };\nconsole.log(typeof plain.weight);\nconsole.log(typeof copy.weight);\n",
		".ts",
	)
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	keyed, properties := 0, 0
	count := func(node any) bool {
		switch read := node.(type) {
		case ir.DynamicKeyedProperty:
			if key, named := read.Key.(ir.StringConstant); named && program.Strings[key.Index] == "weight" {
				keyed++
			}
		case ir.Property:
			if read.Name == "weight" {
				properties++
			}
		}
		return true
	}
	walk(program.Main, count)
	for _, function := range program.Functions {
		walk(function.Body, count)
	}
	if keyed != 1 || properties == 0 {
		test.Fatalf(
			"%d run-time key reads of weight and %d ir.Property reads of it, want the copy's one key read and the literal's Property",
			keyed,
			properties,
		)
	}
}
