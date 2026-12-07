package lower

import (
	"strings"
	"testing"
)

// A collator seen through a view that names compare stops by name at the relation, at any depth the
// host view walk reaches (nodeHostObject's Intl.Collator, #zjndrx5), since its compare isn't a slot of
// its shape. Seen as itself, it lowers on past the walk.
func TestIntlCollatorViewsStopByName(test *testing.T) {
	test.Parallel()
	const collator = `type F = (x: string, y: string) => number;
const c = new Intl.Collator(undefined, { usage: "sort", sensitivity: "variant", numeric: true });
`
	for _, probe := range []struct{ name, source string }{
		{"top", `const v: { compare: F } = c;
console.log(String(v.compare("a", "b")));
`},
		{"array", `const cs: readonly Intl.Collator[] = [c];
const vs: readonly { compare: F }[] = cs;
console.log(String(vs.length));
`},
		{"field", `const box: { readonly c: Intl.Collator } = { c };
const seen: { readonly c: { compare: F } } = box;
console.log(String(seen.c.compare("a", "b")));
`},
		{"callback", `function hand(take: (c: Intl.Collator) => void): void { take(c); }
hand((v: { compare: F }): void => { console.log(String(v.compare("a", "b"))); });
`},
		{"map", `const m = new Map<string, Intl.Collator>([["a", c]]);
const mv: ReadonlyMap<string, { compare: F }> = m;
console.log(String(mv.size));
`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, collator+probe.source, ".ts")
			test.Logf("%s stops at: %v", probe.name, lowerSourceAsError)
			if lowerSourceAsError == nil ||
				!strings.Contains(
					lowerSourceAsError.Error(),
					"which reaches Collator.compare, a member no host registration names",
				) {
				test.Fatalf("want the host view stop naming Collator.compare, got %v", lowerSourceAsError)
			}
		})
	}
	test.Run("itself", func(test *testing.T) {
		test.Parallel()
		_, lowerSourceAsError := lowerSourceAs(
			test,
			collator+"const same: Intl.Collator = c;\nconsole.log(String(same.compare(\"a\", \"b\")));\n",
			".ts",
		)
		test.Logf("itself stops at: %v", lowerSourceAsError)
		if lowerSourceAsError != nil &&
			strings.Contains(lowerSourceAsError.Error(), "a member no host registration names") {
			test.Fatalf("a collator seen as itself reached the host view stop: %v", lowerSourceAsError)
		}
	})
}
