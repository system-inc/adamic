package lower

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOptionalArraySpreadLowering(test *testing.T) {
	test.Parallel()
	for _, fixture := range []struct{ name, stop string }{
		{"92-corpus.ts", ""},
		{"92-identity.ts", ""},
		{"92-kept-join.ts", "a SpreadElement"},
		{"92-mixed.ts", ""},
		{"92-nullish.ts", ""},
		{"92-optional-array-append.ts", ""},
		{"92-order.ts", ""},
		{"92-result.ts", ""},
		{"92-spread-count.ts", ""},
		{"92-unshift.ts", ""},
		// A parenthesized callee ends the chain, so these stop at #492fbpd's stop above the spread gate,
		// with a spread (push, and concat, which the gate never admits) or without one.
		{"92-kept-grouped.ts", "a call of a parenthesized optional chain, whose parentheses end the chain"},
		{"92-grouped-plain.ts", "a call of a parenthesized optional chain, whose parentheses end the chain"},
		{"92-grouped-concat.ts", "a call of a parenthesized optional chain, whose parentheses end the chain"},
	} {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join("..", "..", "internal", "oracle", "testdata", "optional_array_spread", fixture.name)
			source, readError := os.ReadFile(path)
			if readError != nil {
				test.Fatal(readError)
			}
			_, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
			if fixture.stop == "" {
				if lowerSourceAsError != nil {
					test.Fatal(lowerSourceAsError)
				}
				return
			}
			var pending *NotYet
			if !errors.As(lowerSourceAsError, &pending) || pending.What != fixture.stop {
				test.Fatalf("want NotYet %q, got %v", fixture.stop, lowerSourceAsError)
			}
		})
	}
}
