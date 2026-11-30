package lower

import (
	"errors"
	"strings"
	"testing"
)

func TestLibrarySpreadRegExpUnion(t *testing.T) {
	t.Parallel()
	_, err := lowerSource(t, `interface Cursor { readonly lastIndex: number; }
function copy(value: Cursor | { readonly label: string }): void { const result = { ...value }; }
copy(/a/g);`)
	var refused *Refused
	if !errors.As(err, &refused) || !strings.Contains(refused.What, "library class RegExp") {
		t.Fatalf("want RegExp refusal, got %v", err)
	}
}

func TestLibrarySpreadErrorView(t *testing.T) {
	t.Parallel()
	_, err := lowerSource(t, `interface Message { readonly message: string; }
function copy(value: Message): void { const result = { ...value }; }
copy(new Error('bad'));`)
	var refused *Refused
	if !errors.As(err, &refused) || !strings.Contains(refused.What, "library class Error") {
		t.Fatalf("want Error refusal, got %v", err)
	}
}

func TestLibrarySpreadPlainProducers(t *testing.T) {
	t.Parallel()
	_, err := lowerSource(t, `interface Cursor { readonly lastIndex: number; }
class CursorRecord { readonly lastIndex = 2; }
function copy(value: Cursor): void { const result = { ...value }; console.log(Object.keys(result).join(',')); }
const unrelated = /a/g;
copy({ lastIndex: 1 });
copy(new CursorRecord());`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestLibrarySpreadMapView(t *testing.T) {
	t.Parallel()
	_, err := lowerSource(t, `interface Sized { readonly size: number; }
function copy(value: Sized): void { const result = { ...value }; }
copy(new Map<string, number>());`)
	// A Map going where Sized is held is a collection view's argument (collection_views.go), and the spread
	// is a use no view allows, so it stops at the argument before the spread could see it (#8vcnjma).
	var notYet *NotYet
	if !errors.As(err, &notYet) || !strings.HasSuffix(err.Error(), "main.a:3:6: stage 0 can't lower a Map passed into the parameter value, which its function uses other than by size, has, keys, forEach and clear (#8vcnjma) yet") {
		t.Fatalf("want the Map's NotYet at the argument, got %v", err)
	}
}

func TestLibrarySpreadSetView(t *testing.T) {
	t.Parallel()
	_, err := lowerSource(t, `interface Sized { readonly size: number; }
function copy(value: Sized): void { const result = { ...value }; }
copy(new Set<number>());`)
	// A Set going where Sized is held is a collection view's argument (collection_views.go), and the spread
	// is a use no view allows, so it stops at the argument before the spread could see it (#8vcnjma).
	var notYet *NotYet
	if !errors.As(err, &notYet) || !strings.HasSuffix(err.Error(), "main.a:3:6: stage 0 can't lower a Set passed into the parameter value, which its function uses other than by size, has, keys, forEach and clear (#8vcnjma) yet") {
		t.Fatalf("want the Set's NotYet at the argument, got %v", err)
	}
}

func TestLibrarySpreadDateView(t *testing.T) {
	t.Parallel()
	_, err := lowerSource(t, `interface Time { readonly getTime: () => number; }
function copy(value: Time): void { const result = { ...value }; }
copy(new Date(0));`)
	// Time names getTime, a method lib declares on Date, so the view itself stops first, at the call that
	// hands the Date to copy (#sn788gx's census): a Date's methods live on its prototype, never in its
	// runtime shape. The spread's library class refusal is unchanged behind it, and the typed array row
	// below still reaches it.
	const want = "main.a:3:6: stage 0 can't lower a view naming getTime, which lib declares on Date but the runtime's Date doesn't hold (leave getTime out of the view's type) yet"
	var pending *NotYet
	if !errors.As(err, &pending) || !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("want %q, got %v", want, err)
	}
}

func TestLibrarySpreadTypedArrayView(t *testing.T) {
	t.Parallel()
	_, err := lowerSource(t, `interface Length { readonly length: number; }
function copy(value: Length): void { const result = { ...value }; }
copy(new Uint8Array(2));`)
	var refused *Refused
	if !errors.As(err, &refused) || !strings.Contains(refused.What, "library class Uint8Array") {
		t.Fatalf("want Uint8Array refusal, got %v", err)
	}
}
