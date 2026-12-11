package lower

import (
	"strings"
	"testing"
)

// Ruling: Adamic.md#functions.function-expressions.
// Ruling: Adamic.md#control.for-in-fixed-object.
// Ruling: Adamic.md#library.global-constructor-values.
func TestLibraryLanguageBoundaries(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, source, reason string }{
		{"array", `for(const key in [1,2]) { console.log(key); }`, "for...in over an array"},
		{
			"hidden array",
			`const value: {} = [1,2]; for(const key in value) { console.log(key); }`,
			"plain-object origin",
		},
		{
			"parameter",
			`function keys(value: {}): void { for(const key in value) { console.log(key); } } keys({a:1});`,
			"plain-object origin",
		},
		{
			"prototype",
			`const value = {__proto__: {inherited: 1}, own: 2}; for(const key in value) { console.log(key); }`,
			"refuses __proto__ in an object literal",
		},
		{
			"optional object",
			`const value: {x?: number} = {}; for(const key in value) { console.log(key); }`,
			"plain-object origin",
		},
		{
			"optional spread",
			`const source: {x?: number} = {}; const value = {...source}; for(const key in value) { console.log(key); }`,
			"plain-object origin",
		},
		{
			"destructured write",
			`let value: {} = {}; for(const key in value) { console.log(key); } [value] = [[1,2]];`,
			"plain-object origin",
		},
		{"dynamic receiver", `const value = function(this: {x:number}): number { return this.x; };`, "this parameter"},
		{"constructor alias", `const value = Object; console.log(typeof value);`, "outside equality or typeof"},
		{
			"constructor passed",
			`function inspect(value: ObjectConstructor): void { console.log(typeof value); } inspect(Object);`,
			"outside equality or typeof",
		},
		{"inherited field", `const value = {}; const inherited = value.hasOwnProperty;`, "unbound-method"},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, testCase.source)
			if lowerSourceError == nil || !strings.Contains(lowerSourceError.Error(), testCase.reason) {
				test.Fatalf("want %q refusal, got %v", testCase.reason, lowerSourceError)
			}
		})
	}
}
