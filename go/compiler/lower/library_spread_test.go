package lower

import (
	"errors"
	"strings"
	"testing"
)

// Ruling: Adamic.md#shapes.spread-of-library-object.
func TestLibrarySpreadRegExpUnion(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Cursor { readonly lastIndex: number; }
function copy(value: Cursor | { readonly label: string }): void { const result = { ...value }; }
copy(/a/g);`)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) || !strings.Contains(refused.What, "library class RegExp") {
		test.Fatalf("want RegExp refusal, got %v", lowerSourceError)
	}
}

func TestLibrarySpreadErrorView(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Message { readonly message: string; }
function copy(value: Message): void { const result = { ...value }; }
copy(new Error('bad'));`)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) || !strings.Contains(refused.What, "library class Error") {
		test.Fatalf("want Error refusal, got %v", lowerSourceError)
	}
}

func TestLibrarySpreadPlainProducers(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Cursor { readonly lastIndex: number; }
class CursorRecord { readonly lastIndex = 2; }
function copy(value: Cursor): void { const result = { ...value }; console.log(Object.keys(result).join(',')); }
const unrelated = /a/g;
copy({ lastIndex: 1 });
copy(new CursorRecord());`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
}

func TestLibrarySpreadMapView(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Sized { readonly size: number; }
function copy(value: Sized): void { const result = { ...value }; }
copy(new Map<string, number>());`)
	// A Map going where Sized is held is a collection view's argument (lowering_collection_views.go), and the spread
	// is a use no view allows, so it stops at the argument before the spread could see it (#8vcnjma).
	var notYet *NotYet
	if !errors.As(lowerSourceError, &notYet) || !strings.HasSuffix(
		lowerSourceError.Error(),
		"main.a:3:6: stage 0 can't lower a Map passed into the parameter value, which its function uses other than by size, has, keys, forEach and clear (#8vcnjma) yet",
	) {
		test.Fatalf("want the Map's NotYet at the argument, got %v", lowerSourceError)
	}
}

func TestLibrarySpreadSetView(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Sized { readonly size: number; }
function copy(value: Sized): void { const result = { ...value }; }
copy(new Set<number>());`)
	// A Set going where Sized is held is a collection view's argument (lowering_collection_views.go), and the spread
	// is a use no view allows, so it stops at the argument before the spread could see it (#8vcnjma).
	var notYet *NotYet
	if !errors.As(lowerSourceError, &notYet) || !strings.HasSuffix(
		lowerSourceError.Error(),
		"main.a:3:6: stage 0 can't lower a Set passed into the parameter value, which its function uses other than by size, has, keys, forEach and clear (#8vcnjma) yet",
	) {
		test.Fatalf("want the Set's NotYet at the argument, got %v", lowerSourceError)
	}
}

func TestLibrarySpreadDateView(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Time { readonly getTime: () => number; }
function copy(value: Time): void { const result = { ...value }; }
copy(new Date(0));`)
	// Time names getTime, a method lib declares on Date, so the view itself stops first, at the call that
	// hands the Date to copy (#sn788gx's census): a Date's methods live on its prototype, never in its
	// runtime shape. The spread's library class refusal is unchanged behind it, and the typed array row
	// below still reaches it.
	const want = "main.a:3:6: stage 0 can't lower a view naming getTime, which lib declares on Date but the runtime's Date doesn't hold (leave getTime out of the view's type) yet"
	var pending *NotYet
	if !errors.As(lowerSourceError, &pending) || !strings.HasSuffix(lowerSourceError.Error(), want) {
		test.Fatalf("want %q, got %v", want, lowerSourceError)
	}
}

func TestLibrarySpreadTypedArrayView(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Length { readonly length: number; }
function copy(value: Length): void { const result = { ...value }; }
copy(new Uint8Array(2));`)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) || !strings.Contains(refused.What, "library class Uint8Array") {
		test.Fatalf("want Uint8Array refusal, got %v", lowerSourceError)
	}
}
