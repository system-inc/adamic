package lower

import (
	"errors"
	"strings"
	"testing"
)

func TestDetachedOwnRefusals(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"let own = Object.prototype.hasOwnProperty; own.call({}, 'x');",
		"const own = Object.prototype.hasOwnProperty; own('x');",
		"const own = Object.prototype.hasOwnProperty; own.bind({});",
		"const own = Object.prototype.hasOwnProperty; console.log(typeof own);",
		"const own = Object.prototype.hasOwnProperty; const saved = {own};",
		"export const own = Object.prototype.hasOwnProperty;",
		"const own = Object.prototype.hasOwnProperty; const call = own.call;",
		"Object.prototype.hasOwnProperty('x');",
		"Object.prototype.hasOwnProperty?.call({}, 'x');",
		"Object.prototype?.hasOwnProperty.call({}, 'x');",
		"const own=Object.prototype.hasOwnProperty; own?.call({}, 'x');",
	} {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, source)
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) || !strings.Contains(lowerSourceError.Error(), "hasOwnProperty") {
				test.Fatalf("want detached-method refusal, got %v", lowerSourceError)
			}
		})
	}
}

func TestDetachedOwnRepresentation(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"function own(map: object, key: string): boolean {return Object.prototype.hasOwnProperty.call(map,key);} console.log(String(own([], 'length')));",
		"function own(map: object, key: string): boolean {return Object.prototype.hasOwnProperty.call(map,key);} const r:Record<string,number>={}; console.log(String(own(r,'x')));",
		"function own(map: object, key: string): boolean {return Object.prototype.hasOwnProperty.call(map,key);} console.log(String(own(()=>1,'name')));",
		"const own=Object.prototype.hasOwnProperty; own.call(null,'x');",
		"function own(map: object, key: string): boolean {const view={map}; return Object.prototype.hasOwnProperty.call(map,key);}",
		"function own(map: object, key: string): boolean {const other=map; return Object.prototype.hasOwnProperty.call(map,key);}",
	} {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(test, source); lowerSourceError == nil {
				test.Fatal("an erased or unsupported storage representation must not compile")
			}
		})
	}
}

func TestDetachedOwnAreaAdapters(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"const own=Object.prototype.hasOwnProperty; console.log(`${own.apply({x:1},['x'])}`);",
		`const own=Object.prototype.hasOwnProperty; const alias=own; const r:Record<string,number>={}; console.log(String(alias.call(r,'x')));`,
		"const own=Object.prototype.hasOwnProperty; console.log(`${own.call([1],'length')}`);",
		`const values=Object.values; const fixed={x:1}; console.log(values(fixed).join(','));`,
	} {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(test, source); lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
		})
	}
}
