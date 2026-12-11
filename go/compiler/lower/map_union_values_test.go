package lower

import (
	"errors"
	"strings"
	"testing"
)

// Union values fit a Map slot, but that says nothing about unproven types,
// two-word booleans, or the representation and comparison of Map keys. A brand whose
// member can hold a value is refused at its declaration, before any Map reads it.
func TestMapUnionValueBoundaries(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source, reason string
		refused              bool
	}{
		{"boolean_and_undefined", `const map = new Map<string, boolean | undefined>();`, "a Map of", false},
		{"nonprimitive_value", `const map = new Map<string, object>();`, "a Map of", false},
		{"nullable_erased_member", `const map = new Map<string, object | null | string>();`, "a Map of", false},
		{
			"nullable_weak_member",
			`import type { Weak } from "adamic"; interface Link { readonly name: string }; type Value = Weak<Link> | null | string; const map = new Map<string, Value>();`,
			"a Map of",
			false,
		},
		{"unknown_value", `const map = new Map<string, unknown>();`, "a Map of", false},
		{
			"branded_string",
			`type Path = string & { readonly _path: never }; const map = new Map<string, Path>();`,
			"a primitive brand member _path whose type is not void",
			true,
		},
		// A value with no representation: an intersection whose member holds flag as boolean | string, since one
		// whose members all hold it as an optional boolean is an object now (#tq6yzqy).
		{
			"intersection_optional_boolean_field",
			`interface Node { readonly flag?: boolean; } type Value = Node & { readonly flag?: boolean | string; readonly isTypeOnly: true }; const map = new Map<string, Value>();`,
			"a Map of",
			false,
		},
		{"union_keys", `const map = new Map<string | number, string>();`, "a Map whose keys", false},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			if probe.refused {
				var refused *Refused
				if !errors.As(lowerSourceError, &refused) || !strings.Contains(lowerSourceError.Error(), probe.reason) {
					test.Fatalf("want Refused containing %q, got %v", probe.reason, lowerSourceError)
				}
				return
			}
			var notYet *NotYet
			if !errors.As(lowerSourceError, &notYet) || !strings.Contains(lowerSourceError.Error(), probe.reason) {
				test.Fatalf("want NotYet containing %q, got %v", probe.reason, lowerSourceError)
			}
		})
	}
}
