package lower

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// jsonRecovery is tsc's JSON value and record, as stage3's adaptation 52 publishes them, the arm
// Adamic.md#enums.array-is-array-axiom's amendment (Nov 26, @system_adamic on #gcec0bx) admits by its index.
const jsonRecovery = "type AdamicJsonRecoveryValue = string | number | boolean | null | AdamicJsonRecoveryValue[] | AdamicJsonRecoveryObject;\ninterface AdamicJsonRecoveryObject { [key: string]: AdamicJsonRecoveryValue }\n"

// isArrayArgument is where a source's last Array.isArray call takes its argument, by line and column, the place
// arrayIsArray's stop names.
func isArrayArgument(source string) string {
	where := ""
	for index, line := range strings.Split(source, "\n") {
		if column := strings.Index(line, "Array.isArray("); column >= 0 {
			where = fmt.Sprintf(":%d:%d", index+1, column+len("Array.isArray(")+1)
		}
	}
	return where
}

// An index-only arm failing the amendment's conditions keeps today's stop and words at isArray's argument, each handed
// a value Node answers for (Diagnostics' pins on #gcec0bx):
//   - unknown-value: the index holds unknown, which takes a function (condition 2);
//   - callable-value: the index's union holds a function type (condition 2);
//   - length-value: the index holds { length: number }, which every function is assignable to (condition 2's
//     Function test, Diagnostics' ruling on #gcec0bx).
//
// Condition 3 has no whole program here: an interface stored as an array with a string index of its own stops at its
// dictionary storage before any isArray (measured, J-j9pbsdc), so TestArrayPredicateIndexArmValueType's
// closed-world-string-index row holds it on declared types.
//
// Mutants (array_predicate_index_record.mutants.md): M1, condition 2 dropped, every index value admitted, turns
// unknown-value, callable-value and length-value red, each lowering past isArray. M5, the Function test dropped, turns
// length-value red.
// Ruling: Adamic.md#enums.array-is-array-axiom.
func TestArrayPredicateIndexArmRefusals(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, node string }{
		{
			"unknown-value",
			"interface Bag { [key: string]: unknown }\nfunction isList(value: Bag | string[]): boolean { return Array.isArray(value); }\nconsole.log(String(isList(['a'])));\n",
			"true\n",
		},
		{
			"length-value",
			"interface Bag { [key: string]: { length: number } }\nfunction isList(value: Bag | string[]): boolean { return Array.isArray(value); }\nconsole.log(String(isList(['a'])));\n",
			"true\n",
		},
		{
			"callable-value",
			"interface Bag { [key: string]: string | (() => void) }\nfunction isList(value: Bag | string[]): boolean { return Array.isArray(value); }\nconsole.log(String(isList(['a'])));\n",
			"true\n",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if node := runAgreementNode(
				test,
				writeAgreementSource(test, "main.a", row.source),
			); string(node.stdout) != row.node || node.code != 0 {
				test.Fatalf(
					"source Node: exit %d, stdout %q, stderr %q; want %q",
					node.code,
					node.stdout,
					node.stderr,
					row.node,
				)
			}
			_, lowerSourceError := lowerSource(test, row.source)
			var notYet *NotYet
			const what = "Array.isArray on a tuple or an erased object/any/unknown view"
			if where := isArrayArgument(
				row.source,
			); !errors.As(lowerSourceError, &notYet) || !strings.HasSuffix(notYet.Where, where) || notYet.What != what {
				test.Fatalf("want NotYet at %s, %q, got %v", where, what, lowerSourceError)
			}
		})
	}
}

// arrayExcludedIndexArm on declared types, where a type parameter is still one: lowering reads an instantiation's
// types, so a generic arm a program lowers is read at what its instantiation made its type parameter, and only here,
// on the declaration, is the parameter met as a parameter. Condition 2 reads it at its constraint: Bag's V has none
// and fails, Bounded's holds no callable and passes, Loosely's holds one and fails. Record<string, V> resolves to the
// same index (Counts passes, Calls fails), a property beside the index fails condition 1, and so does an index that
// isn't a string's: Numbered's and Language's NumberOnly (her i01, an arm a string[] is assignable to tsc-clean),
// Pattern's template pattern (her i02) and Sym's symbol (her i05), each of whose value types condition 2 would pass.
// A closed world holding an interface stored as an array with a string index of its own (Loose) fails every arm,
// condition 3.
// An object value with no signature fails where lib's Function is assignable to it: Lengths' { length: number } takes
// every function, Lettered's { a: string } none, so Lettered passes (Diagnostics' ruling on #gcec0bx).
//
// Mutants: M1, condition 2 dropped, turns open red on Bag, Loosely, Calls, Unknowns and Lengths; M4, condition 1
// relaxed to any one index signature, turns open red on Numbered, NumberOnly, Pattern and Sym; M5, the Function test
// dropped, turns open red on Lengths; M6, condition 3 dropped, turns closed-world-string-index red on all three.
// Ruling: Adamic.md#enums.array-is-array-axiom.
func TestArrayPredicateIndexArmValueType(test *testing.T) {
	test.Parallel()
	const declarations = jsonRecovery + `interface Bag<V> { [key: string]: V }
interface Bounded<V extends string | number> { [key: string]: V }
interface Loosely<V extends string | (() => void)> { [key: string]: V }
type Counts = Record<string, number>;
type Calls = Record<string, () => void>;
interface Unknowns { [key: string]: unknown }
interface Named { name: string; [key: string]: string }
interface Numbered { [index: number]: string }
type NumberOnly = { [n: number]: string };
interface Lengths { [key: string]: { length: number } }
interface Lettered { [key: string]: { a: string } }
` + "type Pattern = { [k: `x${string}`]: number };\ntype Sym = { [s: symbol]: number };\n"
	for _, probe := range []struct {
		name, source string
		admitted     map[string]bool
	}{
		{"open", declarations, map[string]bool{
			"AdamicJsonRecoveryObject": true,
			"Bag":                      false,
			"Bounded":                  true,
			"Loosely":                  false,
			"Counts":                   true,
			"Calls":                    false,
			"Unknowns":                 false,
			"Named":                    false,
			"Numbered":                 false,
			"NumberOnly":               false,
			"Pattern":                  false,
			"Sym":                      false,
			"Lengths":                  false,
			"Lettered":                 true,
		}},
		{
			"closed-world-string-index",
			declarations + "interface Loose extends ReadonlyArray<string> { [key: string]: unknown }\n",
			map[string]bool{"AdamicJsonRecoveryObject": false, "Bounded": false, "Counts": false},
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", probe.source)})
			if loadError != nil {
				test.Fatal(loadError)
			}
			file := program.Files()[0]
			checked, release := program.Checker(context.Background(), file)
			defer release()
			lowering := &lowering{program: program, checker: checked}
			seen := map[string]bool{}
			for _, statement := range file.Statements.Nodes {
				if statement.Kind != ast.KindInterfaceDeclaration && statement.Kind != ast.KindTypeAliasDeclaration {
					continue
				}
				name := statement.Name().Text()
				want, asked := probe.admitted[name]
				if !asked {
					continue
				}
				seen[name] = true
				declared := checked.GetDeclaredTypeOfSymbol(checked.GetSymbolOfDeclaration(statement))
				if got := lowering.arrayExcludedIndexArm(declared); got != want {
					test.Errorf("%s: arrayExcludedIndexArm %v, want %v", name, got, want)
				}
			}
			if len(seen) != len(probe.admitted) {
				test.Fatalf("asked %d declarations, found %d", len(probe.admitted), len(seen))
			}
		})
	}
}

// An index arm whose value is an object no function is assignable to is in the domain, both ways, as Node answers:
// Lettered's { a: string } passes condition 2, so isArray decides `Lettered | string[]` (Diagnostics' ruling on
// #gcec0bx). M5 leaves it green; M1 does too, since it only admits more.
// Ruling: Adamic.md#enums.array-is-array-axiom.
func TestArrayPredicateIndexArmObjectValueAgrees(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(
		test,
		"interface Lettered { [key: string]: { a: string } }\nfunction isList(value: Lettered | string[]): boolean { return Array.isArray(value); }\nconsole.log(String(isList(['z'])));\nconsole.log(String(isList({ x: { a: 'y' } })));\n",
	)
}

// Language's i01 on #gcec0bx: a number-only index arm takes a string[] tsc-clean, since a number index constrains only
// numeric keys and the array's methods never meet it, and Node calls the value an array, so the arm must stay out of
// the domain. (Her i02 and i05, a template-pattern and a symbol index alone, tsc refuses as written; they're held at
// condition 1 on their declarations in TestArrayPredicateIndexArmValueType.) The program must stop before it lowers
// whole, and it does at its own first stop: a type indexed by a number alone has no native storage, so it stops at
// NumberOnly's declaration (1:21, "... numeric, symbol, patterned or callable dictionary storage", measured,
// J-j9pbsdc), before any isArray. The row asks only that it stops, logging where, so it can't prove condition 1;
// TestArrayPredicateIndexArmValueType's declaration rows are condition 1's proof, which M4 turns red.
// Ruling: Adamic.md#enums.array-is-array-axiom.
func TestArrayPredicateIndexArmKeyRefusals(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, node string }{
		{
			"i01-number-only",
			"type NumberOnly = { [n: number]: string };\ntype Value = string | NumberOnly;\nfunction show(v: Value): string {\n\tif (typeof v === \"object\" && !Array.isArray(v)) return \"record \" + String(v[0]);\n\treturn \"other\";\n}\nconst arr: string[] = [\"a\"];\nconst asArm: NumberOnly = arr;\nconsole.log(show(asArm));\n",
			"other\n",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if node := runAgreementNode(
				test,
				writeAgreementSource(test, "main.ts", row.source),
			); string(node.stdout) != row.node || node.code != 0 {
				test.Fatalf(
					"source Node: exit %d, stdout %q, stderr %q; want %q",
					node.code,
					node.stdout,
					node.stderr,
					row.node,
				)
			}
			_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
			var notYet *NotYet
			var refused *Refused
			if !errors.As(lowerSourceAsError, &notYet) && !errors.As(lowerSourceAsError, &refused) {
				test.Fatalf("want a stop, got %v", lowerSourceAsError)
			}
			test.Logf("stops: %v", lowerSourceAsError)
		})
	}
}

// A read narrowed to one record keeps the narrowed read's stop for every other member held as an object or a record
// (narrowed_union_record_test.go's rule: typeof says object for a dictionary and a class instance alike), however the
// record arm is admitted: an assignment narrows `Box | Dict | number[]` and `Counts | Names | number[]` to the record
// it's handed, and the read beside Box, a class instance, or Names, a second record, stops in its words, at v.
// Only an array member, by the array brand, and null are excluded at a record narrowing (Diagnostics' ruling on
// #gcec0bx).
//
// Mutant (M7): the record narrowing skipping every other object-held or record-held member. Both rows go red.
// Ruling: Adamic.md#enums.array-is-array-axiom.
func TestArrayPredicateIndexArmRecordNarrowingStops(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source string }{
		{
			"class-instance",
			"class Box { n = 5; }\ntype Dict = { [key: string]: number };\nfunction first(): Box | Dict | number[] { return [1]; }\nlet v: Box | Dict | number[] = first();\nv = { a: 1 };\nconsole.log(String(Object.keys(v).length));\n",
		},
		{
			"second-record",
			"type Counts = { [key: string]: number };\ntype Names = { [key: string]: string };\nfunction first(): Counts | Names | number[] { return [1]; }\nlet v: Counts | Names | number[] = first();\nv = { a: 1 };\nconsole.log(String(Object.keys(v).length));\n",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if node := runAgreementNode(
				test,
				writeAgreementSource(test, "main.a", row.source),
			); string(node.stdout) != "1\n" || node.code != 0 {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q; want 1", node.code, node.stdout, node.stderr)
			}
			_, lowerSourceError := lowerSource(test, row.source)
			var notYet *NotYet
			const what = "a narrowed union member whose object tag cannot be checked with typeof; keep differently held object kinds in separately typed variables"
			where := fmt.Sprintf(":6:%d", strings.Index("console.log(String(Object.keys(v).length));", "(v)")+2)
			if !errors.As(lowerSourceError, &notYet) || !strings.HasSuffix(notYet.Where, where) || notYet.What != what {
				test.Fatalf("want NotYet at %s, %q, got %v", where, what, lowerSourceError)
			}
		})
	}
}

// Condition 4 (Lower's probe on #9z2ksv7, read for the index arm): a checked view checks at a read, never at its cast,
// so a view whose target the JSON record takes can put a tuple held as an object behind the arm with nothing read.
// Named's object literal type takes an implicit index, so it's assignable to AdamicJsonRecoveryObject, and the overlap
// view of Named over `[number, number] | Other` reaches the arm; checkArrayArmViews stops the isArray over it, by its
// own words, at its argument. Node prints false for the record it's handed.
//
// Mutant (M3): the index arm not recorded in arrayArmSites. The program lowers past isArray and this goes red.
// Ruling: Adamic.md#enums.array-is-array-axiom.
func TestArrayPredicateIndexArmViewStops(test *testing.T) {
	test.Parallel()
	source := jsonRecovery + `type Named = { readonly name: string };
interface Other { readonly name: string; readonly kind: 'o' }
const pair: [number, number] = [1, 2];
function hold(): [number, number] | Other { return pair; }
const u = hold();
const named = u as Named;
function isList(value: AdamicJsonRecoveryObject | string[]): boolean { return Array.isArray(value); }
console.log(String(isList({ a: 1 })));
`
	path := writeAgreementSource(test, "main.ts", source)
	if node := runAgreementNode(test, path); string(node.stdout) != "false\n" || node.code != 0 {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q; want false", node.code, node.stdout, node.stderr)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	_, lowerError := Lower(context.Background(), program)
	var notYet *NotYet
	const opening = "Array.isArray over AdamicJsonRecoveryObject, which the checked view of Named over "
	if !errors.As(lowerError, &notYet) ||
		notYet.Where != path+isArrayArgument(source) ||
		!strings.HasPrefix(notYet.What, opening) ||
		!strings.HasSuffix(notYet.What, " can hold an array behind, unread") {
		test.Fatalf("want checkArrayArmViews' NotYet at %s, got %v", isArrayArgument(source), lowerError)
	}
}
