package lower

import (
	"errors"
	"strings"
	"testing"
)

// Mutant run and restored: returning the old field-store NotYet instead of Refused
// fails these pins and conformance's refusals/function_expando.a (#4g1avf7).
func TestFunctionExpandoRefused(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, function, property string }{
		{
			"declaration",
			"function greet(): string { return 'hi'; }\ngreet.loud = true;\nconsole.log(String(greet.loud));\n",
			"greet",
			"loud",
		},
		{"arrow", "const greet = () => 'hi';\ngreet.loud = true;\nconsole.log(String(greet.loud));\n", "greet", "loud"},
		{
			"expression",
			"const greet = function(): string { return 'hi'; };\ngreet.loud = true;\nconsole.log(String(greet.loud));\n",
			"greet",
			"loud",
		},
		{
			"element",
			"function greet(): string { return 'hi'; }\ngreet['loud'] = true;\nconsole.log(String(greet.loud));\n",
			"greet",
			"loud",
		},
		{
			"arrow element",
			"const greet = () => 'hi';\ngreet['loud'] = true;\nconsole.log(String(greet.loud));\n",
			"greet",
			"loud",
		},
		{
			"names",
			"function announce(): string { return 'hi'; }\nannounce.volume = 2;\nconsole.log(String(announce.volume));\n",
			"announce",
			"volume",
		},
		{
			"literal typed key",
			"const key = 'loud'; function greet(): string { return 'hi'; }\ngreet[key] = true;\nconsole.log(String(greet.loud));\n",
			"greet",
			"loud",
		},
		// A program with a compound write is refused at the `=` that declares the member, which tsc
		// requires before any compound write type-checks.
		{
			"compound",
			"function greet(): string { return 'hi'; }\ngreet.count = 0;\ngreet.count += 1;\nconsole.log(String(greet.count));\n",
			"greet",
			"count",
		},
		{
			"bracket key not an identifier",
			"function greet(): string { return 'hi'; }\ngreet['a-b'] = 1;\nconsole.log(String(greet['a-b']));\n",
			"greet",
			"a-b",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
				want := "main" +
					extension +
					":2:1: Adamic 0.1 refuses an expando: adding " +
					probe.property +
					" to function " +
					probe.function +
					" after it's made; declare " +
					probe.property +
					" on an object with a call method, or put " +
					probe.function +
					" and " +
					probe.property +
					" in a namespace (adamic/no-expando)"
				var refused *Refused
				if !errors.As(lowerSourceAsError, &refused) || !strings.HasSuffix(lowerSourceAsError.Error(), want) {
					test.Fatalf("got %v, want a refusal ending %q", lowerSourceAsError, want)
				}
			})
		}
	}
}

func TestFunctionExpandoFixes(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"namespace",
			"function greet(): string { return 'hi'; }\nnamespace greet { export const loud = true; }\nconsole.log(greet());\nconsole.log(String(greet.loud));\n",
		},
		{
			"call method",
			"const greet = { call(): string { return 'hi'; }, loud: true };\nconsole.log(greet.call());\nconsole.log(String(greet.loud));\n",
		},
		{
			"declared field write",
			"const greet = { call: () => 'hi', loud: false };\ngreet.loud = true;\nconsole.log(greet.call());\nconsole.log(String(greet.loud));\n",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				lowersAndAgreesWithNodeAs(test, probe.source, extension)
			})
		}
	}
}

func TestFunctionExpandoBypassesStayRefused(test *testing.T) {
	test.Parallel()
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			for _, probe := range []struct{ source, want string }{
				{
					"function greet(): string { return 'hi'; }\n(greet as any).loud = true;\n",
					"a cast the runtime can't check",
				},
				{
					"function greet(): string { return 'hi'; }\n// @ts-ignore\ngreet.loud = true;\n",
					"@ts-ignore suppression directive",
				},
				{
					"function greet(): string { return 'hi'; }\nconsole.log(greet.name);\n",
					"inherited library member name read as an own field",
				},
			} {
				_, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
				var refused *Refused
				if !errors.As(lowerSourceAsError, &refused) || !strings.Contains(refused.What, probe.want) {
					test.Fatalf("got %v, want the existing refusal saying %q", lowerSourceAsError, probe.want)
				}
			}
		})
	}
}
