package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// iterableBuiltinLongest is a for-of over an Iterable<string> parameter, held as a union, that the
// probes below hand built-ins to.
const iterableBuiltinLongest = "function longest(words: Iterable<string>): string { let best = ''; for (const word of words) { if (word.length > best.length) { best = word; } } return best; }\n"

// A built-in Map, Set or array handed straight into a program function's Iterable<T> parameter, whose
// one use is a for-of over it, lowers (#8vcnjma): a Set and an array, each alone and both to one
// function beside a Map's values(), a Map through Iterable<[K, V]>, a generic arrayFrom's instance,
// and a parameter that may be undefined, S2c-3's road, read through ir.Defined past its undefined test:
// iterableArgument admits a nullable Iterable<T> parameter for a built-in as for a generator
// (iterableParameter), so a Set alone goes in through IterableOf there too. The oracle holds what the
// others run to (go/tests/oracle/testdata/iterable_builtins); this holds that they lower at all.
func TestIterableBuiltinsLower(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"a Set", iterableViewWords + iterableBuiltinLongest + "console.log(longest(words));"},
		{"an array", iterableBuiltinLongest + "const xs: string[] = [`a${'b'}`, 'c'];\nconsole.log(longest(xs));"},
		{"a Set, an array and a Map's values()", iterableViewWords +
			iterableBuiltinLongest +
			"const names = new Map<number, string>([[1, `n${'m'}`]]);\nconsole.log(longest(words) + longest(['x', 'yy']) + longest(names.values()));"},
		{"a Map's pairs", iterableViewCounts +
			"function show(items: Iterable<[string, number]>): void { for (const [name, count] of items) { console.log(`${name} ${String(count)}`); } }\nshow(counts);"},
		{
			"arrayFrom's instance over a Set",
			"function arrayFrom<T>(iterator: Iterable<T>): T[] { const result: T[] = []; for (const value of iterator) { result.push(value); } return result; }\nconsole.log(arrayFrom(new Set<number>([1, 2])).join(','));",
		},
		{
			"a parameter that may be undefined",
			"function maybe(items: Iterable<number> | undefined): number { let sum = 0; if (items !== undefined) { for (const value of items) { sum += value; } } return sum; }\nconsole.log(String(maybe(new Set<number>([1, 2]))));",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(test, probe.source); lowerSourceError != nil {
				test.Fatalf("want it to lower, got %v", lowerSourceError)
			}
		})
	}
}

// A built-in handed to an Iterable<T> parameter stops wherever the road isn't the one built
// (#8vcnjma): the parameter read twice, by two for-ofs; one view handed both a Set and a Map, which
// share one heap kind natively, so its dispatch couldn't tell which iterator to make; a program's own
// iterable object beside a Set, an origin the proof doesn't name; and the undefined literal handed to
// an Iterable<T> | undefined parameter beside a Set, an origin the proof doesn't name either, so the
// view stays not yet built, as S2c-3 leaves it for every origin: no generator or collection-iterator
// pin hands that parameter the literal.
func TestIterableBuiltinsStopOffTheirRoad(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, reason string }{
		{
			"read by two for-ofs",
			"function twice(items: Iterable<number>): number { let sum = 0; for (const value of items) { sum += value; } for (const value of items) { sum += value; } return sum; }\nconsole.log(String(twice(new Set<number>([1, 2]))));",
			"a Set passed into the parameter items, read 2 times where one for-of over it is its only use (#8vcnjma)",
		},
		{
			"a Set and a Map to one view",
			iterableViewCounts +
				"function show(items: Iterable<[string, number]>): void { for (const [name, count] of items) { console.log(`${name} ${String(count)}`); } }\nconst pairs = new Set<[string, number]>();\npairs.add([`p${'q'}`, 1]);\nshow(counts);\nshow(pairs);",
			"a view that both a Set and a Map feed",
		},
		{
			"a program's own iterable object",
			iterableViewTotal +
				"const seen = new Set<number>([1, 2]);\nconst wrapped = { [Symbol.iterator](): SetIterator<number> { return seen.values(); } };\nconsole.log(String(total(seen) + total(wrapped)));",
			"a view over an iterable of unproven origin",
		},
		{
			"the undefined literal beside a Set",
			"function maybe(items: Iterable<number> | undefined): number { let sum = 0; if (items !== undefined) { for (const value of items) { sum += value; } } return sum; }\nconsole.log(String(maybe(new Set<number>([1, 2])) + maybe(undefined)));",
			"a view over an iterable of unproven origin (a value made by Undefined)",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			var gap *NotYet
			if !errors.As(lowerSourceError, &gap) || !strings.Contains(gap.What, probe.reason) {
				test.Fatalf("got %v, want a NotYet saying %q", lowerSourceError, probe.reason)
			}
		})
	}
}

// The dispatch of a view a Set and an array feed reads what the view holds by its heap kind: one
// IsMapOrSet before the loop, whose arm makes the Set's values() iterator, and one ArrayIsArray at each
// step over the boxed holder, never a constant chosen by the view's origins (#8vcnjma). The mutant in
// go/tests/oracle/testdata/iterable_builtins/mutants.md is the oracle's side of this.
func TestIterableBuiltinDispatchReadsTheHeapKind(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(
		test,
		iterableViewWords+iterableBuiltinLongest+"console.log(longest(words) + longest(['x', 'yy']));",
	)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	mapTests, arrayTests, iterators := 0, 0, 0
	inspect := func(node any) bool {
		switch node := node.(type) {
		case ir.IsMapOrSet:
			mapTests++
		case ir.ArrayIsArray:
			if _, boxed := viewObjectBoxed(node.Value); boxed {
				arrayTests++
			}
		case ir.CollectionIterator:
			if narrow, isNarrow := node.Collection.(ir.Narrow); isNarrow &&
				narrow.To == ir.Map &&
				node.Part == "values" &&
				node.Set {
				iterators++
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	if mapTests != 1 || arrayTests != 1 || iterators != 1 {
		test.Fatalf(
			"%d Map or Set tests, %d array tests and %d Set iterators made in the dispatch, want one of each",
			mapTests,
			arrayTests,
			iterators,
		)
	}
}
