package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// collectionViewDrain is a function whose parameter is a collection view, { forEach; clear }, called
// with (value, key) callbacks.
const collectionViewDrain = "function drain(collection: { forEach(action: (value: string, key: string) => void): void; clear(): void }): string { const seen: string[] = []; collection.forEach((value: string, key: string): void => { seen.push(`${value}|${key}`); }); collection.clear(); return seen.join(' '); }\n"

// collectionViewForEachKey is tsc's ReadonlyCollection<K> and forEachKey (corePublic.ts:30,
// utilities.ts:758).
const collectionViewForEachKey = "interface ReadonlyCollection<K> { readonly size: number; has(key: K): boolean; keys(): IterableIterator<K>; }\nfunction forEachKey<K, T>(map: ReadonlyCollection<K>, callback: (key: K) => T | undefined): T | undefined { const iterator = map.keys(); for (const key of iterator) { const result = callback(key); if (result) { return result; } } return undefined; }\n"

// A Map or a Set handed straight into a program function's collection view parameter lowers
// (#8vcnjma, wave 2): a Map and a Set through { forEach; clear }, a Set through forEachKey's
// ReadonlyCollection<K>, whose keys() a for-of steps, and size and has through one. In a .ts program,
// since .a refuses `!`, the same members declared optional and called through a non-null assertion,
// whose Coalesce ir.MethodCallee reads through. The oracle holds
// what they run to (go/tests/oracle/testdata/iterable_builtins); this holds that they lower at all.
func TestCollectionViewsLower(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, extension string }{
		{
			"non-null asserted members, in .ts",
			"function drain(collection: { forEach?(action: (value: number, key: string) => void): void; clear?(): void }): number { let total = 0; collection.forEach!((value: number): void => { total += value; }); collection.clear!(); return total; }\nconsole.log(String(drain(new Map<string, number>([['a', 1], ['b', 2]]))));",
			".ts",
		},
		{
			"a Map through { forEach; clear }",
			collectionViewDrain + "console.log(drain(new Map<string, string>([['k', `v${'w'}`]])));",
			"",
		},
		{
			"a Set through { forEach; clear }",
			collectionViewDrain + "console.log(drain(new Set<string>([`a${'b'}`])));",
			"",
		},
		{
			"a Set through forEachKey",
			collectionViewForEachKey +
				"const names = new Set<string>([`a${'b'}`, 'c']);\nconsole.log(String(forEachKey(names, (name: string): string | undefined => name === 'c' ? name : undefined)));",
			"",
		},
		{
			"size and has",
			"interface ReadonlyCollection<K> { readonly size: number; has(key: K): boolean; keys(): IterableIterator<K>; }\nfunction both(map: ReadonlyCollection<string>): boolean { return map.size === 2 && map.has(`a${'b'}`); }\nconsole.log(String(both(new Set<string>(['ab', 'c'])) && both(new Map<string, number>([['ab', 1], ['d', 2]]))));",
			"",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			extension := probe.extension
			if extension == "" {
				extension = ".a"
			}
			if _, lowerSourceAsError := lowerSourceAs(test, probe.source, extension); lowerSourceAsError != nil {
				test.Fatalf("want it to lower, got %v", lowerSourceAsError)
			}
		})
	}
}

// A collection view stops wherever its road isn't the one built (#8vcnjma, wave 2): a Set and a Map
// through one forEachKey, whose keys() makes a SetIterator of one and a MapIterator of the other, or
// through one forEach, which hands a Set's value twice and a Map's value and key, where natively both
// share one heap kind; a program's own object beside a Map, an origin the proof doesn't name; two
// forEach calls through one view whose callbacks differ in type, which the rewrite, pairing calls with
// their records by order alone, won't guess at; and the parameter read other than as a member's
// receiver.
func TestCollectionViewsStopOffTheirRoad(test *testing.T) {
	test.Parallel()
	const both = "a Set and a Map both passed into the parameter"
	for _, probe := range []struct{ name, source, reason string }{
		{
			"a Set and a Map through forEachKey",
			collectionViewForEachKey +
				"console.log(String(forEachKey(new Set<string>(['a']), (name: string): string | undefined => name)));\nconsole.log(String(forEachKey(new Map<string, number>([['b', 1]]), (name: string): string | undefined => name)));",
			both + " map, whose keys() and forEach",
		},
		{
			"a Set and a Map through forEach",
			collectionViewDrain +
				"console.log(drain(new Set<string>(['a'])) + drain(new Map<string, string>([['k', 'v']])));",
			both + " collection, whose keys() and forEach",
		},
		{
			"a program's own object",
			collectionViewDrain +
				"const own = { forEach(action: (value: string, key: string) => void): void { action('o', 'p'); }, clear(): void {} };\nconsole.log(drain(new Map<string, string>([['k', 'v']])) + drain(own));",
			"a Map passed into the parameter collection, a collection view whose other origins its proof can't name",
		},
		{
			"two forEach calls with callbacks of different types",
			"function both(collection: { forEach(action: (value: string, key: string) => void): void }): string { const seen: string[] = []; collection.forEach((value: string): void => { seen.push(value); }); collection.forEach((value: string, key: string): void => { seen.push(key); }); return seen.join(' '); }\nconsole.log(both(new Map<string, string>([['k', `v${'w'}`]])));",
			"forEach through a collection view called with callbacks of different types (#8vcnjma)",
		},
		{
			"the parameter read otherwise",
			"function keep(collection: { clear(): void }, into: { clear(): void }[]): void { into.push(collection); collection.clear(); }\nkeep(new Set<string>(['a']), []);",
			"a Set passed into the parameter collection, which its function uses other than by size, has, keys, forEach and clear",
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

// A Set's forEach through a view that declares its callback as (value, key) is the Set's own, its Set
// flag the proven origin's and never the view's declared type, behind one heap-kind test at the
// function's entry (#8vcnjma, wave 2). The mutant in
// go/tests/oracle/testdata/iterable_builtins/mutants.md, the flag taken from the declared type, is red
// here as well as in set_through_map_view.a.
func TestCollectionViewForEachTakesItsOrigins(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(
		test,
		collectionViewDrain+"console.log(drain(new Set<string>([`a${'b'}`])));",
	)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	guards, setVisits, clears, reads := 0, 0, 0, 0
	inspect := func(node any) bool {
		switch node := node.(type) {
		case ir.IsMapOrSet:
			guards++
		case ir.MapForEach:
			if node.Set {
				setVisits++
			}
		case ir.MapClear:
			clears++
		case ir.Property:
			// A member read off the view is what a call through it would leave behind.
			if node.Name == "forEach" || node.Name == "clear" {
				reads++
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	if guards != 1 || setVisits != 1 || clears != 1 || reads != 0 {
		test.Fatalf(
			"%d heap-kind tests, %d Set forEach visits, %d clears and %d member reads left on the view, want 1, 1, 1 and 0",
			guards,
			setVisits,
			clears,
			reads,
		)
	}
}
