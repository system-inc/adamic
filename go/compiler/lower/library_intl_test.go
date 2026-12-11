package lower

import (
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// intlCollatorConstruct is tsc's construction (core.ts:2100), its locale a string | undefined.
const intlCollatorConstruct = "function make(locale: string | undefined): Intl.Collator {\n\treturn new Intl.Collator(locale, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\n}\n"

// tsc's collator lowers (#zjndrx5 head 1): new Intl.Collator from its locale and its options literal,
// its options exactly as tsc writes them, and compare called on the collator, directly, through
// a variable and inside the arrow tsc's comparer is. compare read as a value off the new expression
// itself lowers too (#9tw2b9z, Runtime's ruling (b)), into a slot that sees it exactly as itself: a const
// with no annotation, as tsc's comparer holds it, a const of its type and a parameter of its type. The oracle holds
// what they run to (go/internal/ oracle's library_intl_test.go and library_intl_compare_value_test.go); this holds that
// they lower, to one IntlCollatorNew each.
func TestIntlCollatorLowers(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source string
		made         int
	}{
		{"tsc's construction", intlCollatorConstruct + "console.log(typeof make(undefined));\n", 1},
		{
			"an undefined locale written in place",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log(typeof collator);\n",
			1,
		},
		{"compare through a variable", intlCollatorConstruct +
			"const collator = make(undefined);\nconsole.log(String(collator.compare(\"a\", \"b\")));\n", 1},
		{
			"compare in tsc's comparer",
			intlCollatorConstruct +
				"function comparer(locale: string | undefined): (a: string, b: string) => number {\n\tconst collator = make(locale);\n\treturn (a, b) => collator.compare(a, b);\n}\nconsole.log(String(comparer(undefined)(\"a\", \"b\")));\n",
			1,
		},
		{
			"compare on the new collator",
			"console.log(String(new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true }).compare(\"a\", \"b\")));\n",
			1,
		},
		{
			"compare read off the new collator, as tsc does",
			"const comparer = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true }).compare;\nconsole.log(typeof comparer);\n",
			1,
		},
		{
			"compare off the new collator into a slot of its type",
			"const compare: (x: string, y: string) => number = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true }).compare;\nconsole.log(typeof compare);\n",
			1,
		},
		{
			"compare off the new collator handed to a parameter of its type",
			"function run(compare: (x: string, y: string) => number): string {\n\treturn typeof compare;\n}\nconsole.log(run(new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true }).compare));\n",
			1,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceError := lowerSource(test, probe.source)
			if lowerSourceError != nil {
				test.Fatalf("want it to lower, got %v", lowerSourceError)
			}
			if made := intlCollatorsMade(program); made != probe.made {
				test.Errorf("got %d IntlCollatorNew, want %d", made, probe.made)
			}
		})
	}
}

// intlCollatorsMade counts the IntlCollatorNew expressions a program holds, wherever they are.
func intlCollatorsMade(program *ir.Program) int {
	made := 0
	var walk func(reflect.Value)
	walk = func(value reflect.Value) {
		if !value.IsValid() {
			return
		}
		// Counted as the struct itself, so an interface holding one, which the walk passes through to
		// reach it, isn't counted again.
		if value.Kind() == reflect.Struct && value.Type() == reflect.TypeFor[ir.IntlCollatorNew]() {
			made++
		}
		switch value.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !value.IsNil() {
				walk(value.Elem())
			}
		case reflect.Struct:
			for index := range value.NumField() {
				if value.Type().Field(index).IsExported() {
					walk(value.Field(index))
				}
			}
		case reflect.Slice, reflect.Array:
			for index := range value.Len() {
				walk(value.Index(index))
			}
		}
	}
	walk(reflect.ValueOf(program.Main))
	for _, function := range program.Functions {
		walk(reflect.ValueOf(function.Body))
	}
	return made
}

// Every other road to a collator is a compile-time NotYet that says what it is, at it (Adamic's three
// conditions at 06:39Z, the note after them at 06:40Z and Language's roads at 06:41Z): an option
// changed, added, cast or missing, options in another order, quoted, spread, shorthand, held in a const
// or handed back by a call, another locale type, no options or no arguments, resolvedOptions,
// supportedLocalesOf, Intl.Collator called without new and a class extending it. Of the enumerations,
// Object.hasOwn would answer from native's own compare slot, so it's a NotYet by name, as a write by
// key and Object.assign onto a collator are (go/tests/oracle's
// TestIntlCollatorWritesAndCopiesStopByName holds the rest of Runtime's roads on head 1's C); for...in
// and JSON.stringify stop in their own words; Object.keys, an in test and a run-time key read stop at
// run time (go/tests/oracle's own_keys.a, in_compare.a and reflect_get's stop_host_collator.a), so
// none lists compare (Runtime's must 2). compare read as a value anywhere but off the new expression itself
// into a slot that sees it exactly as itself (#9tw2b9z) stays the method value refusal: off a held
// collator, into a wider slot, held in a let, as an === operand, handed to sort, and through call or bind.
// Mutants: the value test dropped, so "numeric: false" lowers; an unknown option let by, so "caseFirst
// added" lowers; the resolvedOptions and without-new stops dropped, so those rows meet other words.
func TestIntlCollatorOtherRoadsAreNotYet(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, want string }{
		{
			"numeric: false",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: false });\nconsole.log(typeof collator);\n",
			"main.a:1:88: stage 0 can't lower new Intl.Collator with the option numeric: false (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"caseFirst added",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true, caseFirst: \"upper\" });\nconsole.log(typeof collator);\n",
			"main.a:1:103: stage 0 can't lower new Intl.Collator with the option caseFirst (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"sensitivity base",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"base\", numeric: true });\nconsole.log(typeof collator);\n",
			"main.a:1:64: stage 0 can't lower new Intl.Collator with the option sensitivity: \"base\" (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"numeric cast to boolean",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true as boolean });\nconsole.log(typeof collator);\n",
			"main.a:1:88: stage 0 can't lower new Intl.Collator with the option numeric: true as boolean (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"options in another order",
			"const collator = new Intl.Collator(undefined, { numeric: true, usage: \"sort\", sensitivity: \"variant\" });\nconsole.log(typeof collator);\n",
			"main.a:1:49: stage 0 can't lower new Intl.Collator with its options in another order than tsc's (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"quoted option names",
			"const collator = new Intl.Collator(undefined, { \"usage\": \"sort\", \"sensitivity\": \"variant\", \"numeric\": true });\nconsole.log(typeof collator);\n",
			"main.a:1:49: stage 0 can't lower new Intl.Collator with an option that isn't a plain field (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"a spread of options",
			"const base: Intl.CollatorOptions = { usage: \"sort\" };\nconst collator = new Intl.Collator(undefined, { ...base, sensitivity: \"variant\", numeric: true });\nconsole.log(typeof collator);\n",
			"main.a:2:49: stage 0 can't lower new Intl.Collator with an option that isn't a plain field (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"options held in a const",
			"const options: Intl.CollatorOptions = { usage: \"sort\", sensitivity: \"variant\", numeric: true };\nconst collator = new Intl.Collator(undefined, options);\nconsole.log(typeof collator);\n",
			"main.a:2:47: stage 0 can't lower new Intl.Collator with options that aren't an object literal written in place (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"options from a call",
			"function options(): Intl.CollatorOptions {\n\treturn { usage: \"sort\", sensitivity: \"variant\", numeric: true };\n}\nconst collator = new Intl.Collator(undefined, options());\nconsole.log(typeof collator);\n",
			"main.a:4:47: stage 0 can't lower new Intl.Collator with options that aren't an object literal written in place (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"an option missing",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\" });\nconsole.log(typeof collator);\n",
			"main.a:1:47: stage 0 can't lower new Intl.Collator without the option numeric (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{
			"a shorthand option",
			"const numeric = true;\nconst collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric });\nconsole.log(typeof collator);\n",
			"main.a:2:88: stage 0 can't lower new Intl.Collator with an option that isn't a plain field (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet",
		},
		{"no options", "const collator = new Intl.Collator(undefined);\nconsole.log(typeof collator);\n",
			"main.a:1:18: stage 0 can't lower new Intl.Collator without exactly a locale and options (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet"},
		{"no arguments", "const collator = new Intl.Collator();\nconsole.log(typeof collator);\n",
			"main.a:1:18: stage 0 can't lower new Intl.Collator without exactly a locale and options (only tsc's { usage: \"sort\", sensitivity: \"variant\", numeric: true } is built) yet"},
		{
			"a list of locales",
			"const collator = new Intl.Collator([\"en\"], { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log(typeof collator);\n",
			"main.a:1:36: stage 0 can't lower new Intl.Collator with a locale that isn't a string or undefined (a list of locales isn't built yet) yet",
		},
		{
			"resolvedOptions",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconst options = collator.resolvedOptions();\nconsole.log(typeof options);\n",
			"main.a:2:17: stage 0 can't lower Intl.Collator's resolvedOptions yet",
		},
		{
			"supportedLocalesOf",
			"const locales = Intl.Collator.supportedLocalesOf(\"en\");\nconsole.log(String(locales.length));\n",
			"main.a:1:17: stage 0 can't lower Intl.Collator.supportedLocalesOf yet",
		},
		{
			"called without new",
			"const collator = Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log(typeof collator);\n",
			"main.a:1:18: stage 0 can't lower Intl.Collator called without new yet",
		},
		{"a class extending it", "class Sorter extends Intl.Collator {}\nconsole.log(typeof new Sorter());\n",
			"main.a:1:22: stage 0 can't lower a class extending Intl.Collator yet"},
		{
			"Object.hasOwn of compare",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log(String(Object.hasOwn(collator, \"compare\")));\n",
			"main.a:2:20: stage 0 can't lower Object.hasOwn on an Intl.Collator, which has no own property on Node yet",
		},
		{
			"a write to compare by key",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\ncollator[\"compare\"] = (a: string, b: string): number => a.length - b.length;\nconsole.log(\"wrote\");\n",
			"main.a:2:1: stage 0 can't lower a write to an Intl.Collator's compare, which Node's collator holds only on Intl.Collator.prototype (compare there is a getter, and writing it throws a TypeError) yet",
		},
		{
			"a compound write to compare",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\ncollator.compare ??= (a: string, b: string): number => a.length - b.length;\nconsole.log(\"wrote\");\n",
			"main.a:2:1: stage 0 can't lower a write to an Intl.Collator's compare, which Node's collator holds only on Intl.Collator.prototype (compare there is a getter, and writing it throws a TypeError) yet",
		},
		{
			"a destructuring write to compare",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\n({ compare: collator.compare } = { compare: (a: string, b: string): number => a.length - b.length });\nconsole.log(\"wrote\");\n",
			"can't lower a write to an Intl.Collator's compare, which Node's collator holds only on Intl.Collator.prototype (compare there is a getter, and writing it throws a TypeError) yet",
		},
		{
			"Object.assign onto one",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nObject.assign(collator, {});\nconsole.log(\"assigned\");\n",
			"main.a:2:1: stage 0 can't lower Object.assign on an Intl.Collator, which has no own property on Node yet",
		},
		{
			"for...in over one",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nfor (const key in collator) {\n\tconsole.log(key);\n}\n",
			"stage 0 can't lower for...in without a proven fixed plain-object origin",
		},
		{
			"JSON.stringify of one",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log(JSON.stringify(collator) ?? \"undefined\");\n",
			"a library value whose own fields aren't what Node prints yet",
		},
		{
			"compare off a held collator into a const",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconst compare = collator.compare;\nconsole.log(String(compare(\"a\", \"b\")));\n",
			"main.a:2:17: Adamic 0.1 refuses a method read as a value (compare would lose its object, and this with it)",
		},
		{
			"compare off a held collator into a slot of its type",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconst compare: (x: string, y: string) => number = collator.compare;\nconsole.log(typeof compare);\n",
			"main.a:2:51: Adamic 0.1 refuses a method read as a value (compare would lose its object, and this with it)",
		},
		{
			"compare off a held collator handed to a parameter of its type",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nfunction run(compare: (x: string, y: string) => number): string {\n\treturn typeof compare;\n}\nconsole.log(run(collator.compare));\n",
			"main.a:5:17: Adamic 0.1 refuses a method read as a value (compare would lose its object, and this with it)",
		},
		{
			"compare into a wider slot",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconst compare: (x: string, y: string) => unknown = collator.compare;\nconsole.log(typeof compare);\n",
			"main.a:2:52: Adamic 0.1 refuses a method read as a value (compare would lose its object, and this with it)",
		},
		{
			"compare held in a let",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nlet compare = collator.compare;\nconsole.log(typeof compare);\n",
			"main.a:2:15: Adamic 0.1 refuses a method read as a value (compare would lose its object, and this with it)",
		},
		{
			"compare as an === operand",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log(String(collator.compare === collator.compare));\n",
			"main.a:2:20: Adamic 0.1 refuses a method read as a value (compare would lose its object, and this with it)",
		},
		{
			"compare handed to sort",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log([\"b\", \"a\"].sort(collator.compare).join());\n",
			"main.a:2:29: Adamic 0.1 refuses a method read as a value (compare would lose its object, and this with it)",
		},
		{
			"compare through call",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log(String(collator.compare.call(collator, \"a\", \"b\")));\n",
			"main.a:2:20: Adamic 0.1 refuses a method read as a value (compare would lose its object, and this with it)",
		},
		{
			"compare through bind",
			"const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconst bound = collator.compare.bind(collator);\nconsole.log(String(bound(\"a\", \"b\")));\n",
			"main.a:2:15: stage 0 can't lower bind of an inherited library function without a declared callback type yet",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			if lowerSourceError == nil || !strings.Contains(lowerSourceError.Error(), probe.want) {
				test.Errorf("got %v, want a stop containing %q", lowerSourceError, probe.want)
			}
		})
	}
}

// delete collator.compare is true on Node, which has no own compare to delete, and compare still
// reads. TypeScript refuses the program itself, since compare isn't optional (TS2790), so it never
// reaches lowering, and that's the pin (Runtime's must on #zjndrx5 head 1's C).
func TestIntlCollatorDeleteOfCompareIsTypeScriptsError(test *testing.T) {
	test.Parallel()
	source := "const collator = new Intl.Collator(undefined, { usage: \"sort\", sensitivity: \"variant\", numeric: true });\nconsole.log(String(delete collator.compare));\nconsole.log(typeof collator.compare);\n"
	_, loadError := load.Load([]string{writeAgreementSource(test, "main.a", source)})
	if loadError == nil || !strings.Contains(loadError.Error(), "TS2790") {
		test.Fatalf("got %v, want TypeScript's TS2790, the operand of delete must be optional", loadError)
	}
}
