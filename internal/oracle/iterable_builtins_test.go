package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/lower"
)

// iterableBuiltinStops are testdata/iterable_builtins' programs that stay not yet built, each by the
// whole of its stop after the program's path.
var iterableBuiltinStops = map[string]string{
	"stop_user_iterable.a":            ":6:25: stage 0 can't lower a view over an iterable of unproven origin (a value made by ObjectLiteral) yet",
	"stop_passed_on.a":                ":17:18: stage 0 can't lower a Set passed into the parameter items, read 2 times where one for-of over it is its only use (#8vcnjma) yet",
	"stop_for_each_key_set_and_map.a": ":23:31: stage 0 can't lower a Set and a Map both passed into the parameter map, whose keys() and forEach make what a Set's and a Map's make differently, where the runtime holds both alike (#8vcnjma) yet",
	"stop_mixed_for_each.a":           ":12:19: stage 0 can't lower a Set and a Map both passed into the parameter collection, whose keys() and forEach make what a Set's and a Map's make differently, where the runtime holds both alike (#8vcnjma) yet",
	"stop_user_collection.a":          ":18:26: stage 0 can't lower a Map passed into the parameter collection, a collection view whose other origins its proof can't name (a value made by ObjectLiteral) (#8vcnjma) yet",
}

// A built-in Map, Set or array handed where a program function's Iterable<T> parameter is held
// (#8vcnjma, wave 1): the roads tsc's getSpellingSuggestion and arrayFrom are handed a Set and arrays
// by. Each program in testdata/iterable_builtins but the stops goes through IterableOf with what it
// holds, and agrees with Node natively, sanitized and on the JavaScript backend, and leaks nothing
// where it finishes (generatorAgrees): a Set and an array through a getSpellingSuggestion-shaped
// suggest<T>, the Set's held as a union and the array's of objects; a Map through Iterable<[K, V]>,
// destructured and read whole; arrayFrom<T> over a Set of numbers and one of strings; a Map gaining a
// key, a Set losing one and gaining one, and an array pushed onto, each while the for-of walks it, as
// Node's live iterators see them; and one function handed a Set, an array and a Map's values(), whose
// dispatch must choose its arm by the heap kind. The stops hold their words: a program's own object
// with a [Symbol.iterator] beside a Set, which the view's proof doesn't name, and a parameter a Set is
// handed to that is read by more than its for-of.
//
// Since wave 2, a Map or a Set handed where a collection view is held, an object type whose members are
// a Map's or a Set's own size, has, keys, forEach and clear (lower/collection_views.go): tsc's clearMap,
// verbatim, handed Maps, its callbacks called in insertion order and the Map empty after; tsc's
// forEachKey handed a ReadonlySet, whose keys() its for-of steps, with size and has beside it; a Map
// gaining keys inside its own forEach, visited as Node visits them; and a Set through a view that
// declares forEach's callback as (value, key), handed each value twice as Node hands it; and a Map
// through a view whose forEach and clear are optional, called through a non-null assertion in a .ts
// program, since .a refuses `!`, whose check
// the rewrite reads through (ir.MethodCallee) and drops with the call. Three stay not
// yet built, each in its words: forEachKey handed a Set and a Map, whose keys() differ by a tag the
// runtime's map doesn't hold, so a set flag on it would lift that stop; one forEach view handed a Set
// and a Map; and a program's own object beside a Map. The mutants are in
// testdata/iterable_builtins/mutants.md.
func TestIterableBuiltins(t *testing.T) {
	t.Parallel()
	directory := "internal/oracle/testdata/iterable_builtins"
	entries, err := os.ReadDir(filepath.Join(repository, directory))
	if err != nil {
		t.Fatal(err)
	}
	programs := 0
	for _, entry := range entries {
		// A .ts program holds what .a refuses, a non-null assertion (asserted_members.ts).
		if extension := filepath.Ext(entry.Name()); extension != ".a" && extension != ".ts" {
			continue
		}
		programs++
		t.Run(entry.Name(), func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs(filepath.Join(repository, directory, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			program, err := lowered(t, path)
			if stop, stops := iterableBuiltinStops[entry.Name()]; stops {
				var notYet *lower.NotYet
				if !errors.As(err, &notYet) || err.Error() != path+stop {
					t.Fatalf("want NotYet %q, got %v", path+stop, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Lower: %v", err)
			}
			if handed := iterableBuiltinsHanded(reflect.ValueOf(program.Main)) + iterableBuiltinsHanded(reflect.ValueOf(program.Functions)); handed == 0 {
				t.Fatal("no Map, Set or array handed in through IterableOf")
			}
			generatorAgrees(t, directory+"/"+entry.Name())
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != 16 {
		t.Fatalf("%d programs in %s, want 16: a program added or removed needs this count changed with it", programs, directory)
	}
}

// iterableBuiltinsHanded counts the IterableOf nodes under value that hold a Map, a Set or an array.
func iterableBuiltinsHanded(value reflect.Value) int {
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if value.IsNil() {
			return 0
		}
		return iterableBuiltinsHanded(value.Elem())
	case reflect.Slice, reflect.Array:
		count := 0
		for index := 0; index < value.Len(); index++ {
			count += iterableBuiltinsHanded(value.Index(index))
		}
		return count
	case reflect.Struct:
		count := 0
		if of, isIterable := value.Interface().(ir.IterableOf); isIterable && of.Of != 0 {
			count++
		}
		for index := 0; index < value.NumField(); index++ {
			if field := value.Field(index); field.CanInterface() {
				count += iterableBuiltinsHanded(field)
			}
		}
		return count
	}
	return 0
}
