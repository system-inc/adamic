package lower

import (
	"errors"
	"strings"
	"testing"
)

func TestTypedArraysLower(test *testing.T) {
	test.Parallel()
	for _, kind := range []string{"Uint8Array", "Uint16Array", "Int32Array", "Float64Array"} {
		test.Run(kind, func(test *testing.T) {
			test.Parallel()
			if kind == "Uint16Array" {
				lowersAndAgreesWithNode(test, `console.log(new Uint16Array(3).byteLength.toString());`)
			}
			lowersAndAgreesWithNode(test, `const source: number[] = [300, -1, NaN];
const values = new `+kind+`(source);
console.log(values.length.toString());
for (const value of values) { console.log(value.toString()); }
values[0] = 300;
values.fill(-1, 1);
values.set(values.subarray(0, 1), 2);
for (const value of values) { console.log(value.toString()); }
console.log((values[values.length] ?? -999).toString());
`)
		})
	}
}

// Ruling: Adamic.md#library.typed-arrays.
func TestTypedArrayGaps(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ source, message string }{
		{`const b = new ArrayBuffer(4);`, "ArrayBuffer"},
		{`const b = new SharedArrayBuffer(4);`, "sharing typed arrays across parallel tasks"},
		{
			`function size(b: SharedArrayBuffer): number { return b.byteLength; }`,
			"sharing typed arrays across parallel tasks",
		},
		{`const v = new DataView(new ArrayBuffer(4));`, "DataView"},
		{`const b = new ArrayBuffer(4, {maxByteLength: 8});`, "resizable ArrayBuffer"},
		{`const v = new Int8Array(4);`, "typed array element type Int8Array"},
		{`const v = new Uint32Array(4);`, "typed array element type Uint32Array"},
		{`const v = new Uint16Array(4); const b = new Uint16Array(v.buffer);`, "another view's buffer"},
		{`const v = new Uint8Array(4); const b = new Uint8Array(v.buffer);`, "another view's buffer"},
		{`const v = new Uint8Array(4); v.set(new Int32Array(2));`, "different element type"},
		{`const v = new Uint8Array(4); console.log(v.slice(1).length.toString());`, "typed array method slice"},
		{
			`const v = new Uint8Array(2); try { v.set(new Uint8Array(3)); } catch { console.log('caught'); }`,
			"a try around typed array set",
		},
		{
			`function size(): number { return -1; } try { const v = new Uint8Array(size()); } catch { console.log('caught'); }`,
			"a try around typed array length conversion",
		},
	} {
		_, lowerSourceError := lowerSource(test, probe.source)
		var gap *NotYet
		if !errors.As(lowerSourceError, &gap) || !strings.Contains(lowerSourceError.Error(), probe.message) {
			test.Errorf("%s: want %q, got %v", probe.source, probe.message, lowerSourceError)
		}
	}
}

func TestTypedArrayViewsCannotChangeRepresentation(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"const narrow = new Uint8Array(2); const shape: {readonly length: number} = narrow;",
		"const narrow = new Uint8Array(2); const shape = narrow as {readonly length: number};",
		"const source = {data: new Uint8Array(2)}; const wide: {readonly data: {readonly length: number}} = source;",
	} {
		_, lowerSourceError := lowerSource(test, source)
		var gap *NotYet
		if !errors.As(lowerSourceError, &gap) {
			test.Errorf("representation change accepted: %s: %v", source, lowerSourceError)
		}
	}
}

func TestTypedArrayFromArray(test *testing.T) {
	test.Parallel()
	// Only native shows FromArray selecting the array-copy constructor rather than the length constructor.
	lowersAndAgreesWithNodeNative(test, "TypedArrayFromArray")
}

func TestTypedArrayFromEmptyArray(test *testing.T) {
	test.Parallel()
	// Only native shows FromArray selecting the empty-array constructor rather than the length constructor.
	lowersAndAgreesWithNodeNative(test, "TypedArrayFromEmptyArray")
}
