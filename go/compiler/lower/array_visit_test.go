package lower

import (
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A visit whose callee is parenthesized, (xs.forEach)(f) or (xs.find)(f), is xs.forEach(f) or xs.find(f): it lowers,
// and to the same ArrayVisit (#x490w4a). Reading the receiver for the view check off the unskipped callee panicked on
// the ParenthesizedExpression. The callback's type is the checker's number, so it's required named in both, not equal.
func TestArrayVisitParenthesizedCallee(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		method, source string
	}{
		{
			"forEach",
			"function each(f: (n: number) => void): void { VISIT; }\neach((n: number): void => { console.log(String(n)); });\n",
		},
		{
			"find",
			"function first(f: (n: number) => boolean): number | undefined { return VISIT; }\nconst found = first((n: number): boolean => n > 1);\nif (found !== undefined) { console.log(String(found)); }\n",
		},
	} {
		plainCall, parenthesizedCall := "xs."+probe.method+"(f)", "(xs."+probe.method+")(f)"
		plain := arrayVisitLowered(
			test,
			plainCall,
			"const xs: number[] = [1 + 0, 2, 3];\n"+strings.ReplaceAll(probe.source, "VISIT", plainCall),
		)
		parenthesized := arrayVisitLowered(
			test,
			parenthesizedCall,
			"const xs: number[] = [1 + 0, 2, 3];\n"+strings.ReplaceAll(probe.source, "VISIT", parenthesizedCall),
		)
		if plain.CallbackType == 0 || parenthesized.CallbackType == 0 {
			test.Errorf(
				"%s: callback types %d and %d, want both named",
				probe.method,
				plain.CallbackType,
				parenthesized.CallbackType,
			)
		}
		plain.CallbackType, parenthesized.CallbackType = 0, 0
		if !reflect.DeepEqual(plain, parenthesized) {
			test.Errorf("%s lowers to %#v, want %s's %#v", parenthesizedCall, parenthesized, plainCall, plain)
		}
	}
}

// arrayVisitLowered lowers source and gives back the one ArrayVisit in its functions, stopping the test on a panic, an
// error, or other than one visit.
func arrayVisitLowered(test *testing.T, call, source string) (visit ir.ArrayVisit) {
	test.Helper()
	defer func() {
		if recovered := recover(); recovered != nil {
			test.Fatalf("%s panicked: %v", call, recovered)
		}
	}()
	program, lowerSourceError := lowerSource(test, source)
	if lowerSourceError != nil {
		test.Fatalf("%s: %v", call, lowerSourceError)
	}
	visits := 0
	for _, function := range program.Functions {
		walk(function.Body, func(node any) bool {
			if found, isVisit := node.(ir.ArrayVisit); isVisit {
				visits++
				visit = found
			}
			return true
		})
	}
	if visits != 1 {
		test.Fatalf("%s: found %d visits, want one", call, visits)
	}
	return visit
}
