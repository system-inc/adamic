package lower

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOptionalRegExpReceiverLowering(test *testing.T) {
	test.Parallel()
	for _, fixture := range []struct{ name, stop string }{
		{"121-condition.ts", ""},
		{"121-corpus.ts", ""},
		{"121-exec.ts", "an optional RegExp call"},
		{"121-global.ts", ""},
		{"121-kept-chain.ts", "an optional RegExp call"},
		{"121-kept-dynamic.ts", "RegExp with a nonconstant pattern"},
		{"121-kept-grouped.ts", "a call of a parenthesized optional chain, whose parentheses end the chain"},
		{"121-kept-spread.ts", "a call through ?. (an optional call)"},
		{"121-nested-argument.ts", ""},
		{"121-nullish.ts", ""},
		{"121-once.ts", ""},
		{"121-optional-regexp-test.ts", ""},
		{"121-parenthesized-receiver.ts", ""},
		{"121-result.ts", ""},
		{"121-ungrouped-cleared.ts", ""},
	} {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(
				"..", "..", "internal", "oracle", "testdata", "optional_regexp_receiver", fixture.name,
			)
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
