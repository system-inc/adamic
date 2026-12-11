package lower

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// Each row's overload is refused at a direct call that resolves to it, run's, since a declaration alone
// no longer stops (#4czdn4q). The first three places are measured (J-7bkh7xq). Result covariance promises a Dog
// where the implementation builds an Animal, a result no call can check. It was a branded Path: with a true brand,
// run's Path parameter meets the brand rule at 1:13 first (J-2e48bb1), which the declaration's stop used to hide,
// and with a phantom one the census serves overload 1, so it lowers (J-a2rsfvq).
// Ruling: Adamic.md#classes.overload-signatures-erased.
func TestCensusOverloadRelation(test *testing.T) {
	test.Parallel()
	probes := []struct{ name, source, diagnostic, where string }{
		{"parameter contravariance", `interface Animal { readonly name: string; }
interface Dog extends Animal { readonly bark: string; }
interface Handler { handle(animal: Animal): void; }
interface DogHandler { handle(dog: Dog): void; }
function serve(handler: DogHandler): string;
function serve(handler: Handler): string { handler.handle({ name: 'cat' }); return 'written'; }
function run(handler: DogHandler): string { return serve(handler); }
`, "overload 1 of serve parameter handler", "main.a:7:52"},
		{"generic parameter constraints", `interface Animal { readonly name: string; }
interface Dog extends Animal { readonly bark: string; }
interface Handler { handle(animal: Animal): void; }
interface DogHandler { handle(dog: Dog): void; }
function serve<T extends DogHandler>(handler: T): string;
function serve<U extends Handler>(handler: U): string { handler.handle({ name: 'cat' }); return 'written'; }
function run(handler: DogHandler): string { return serve(handler); }
`, "overload 1 of serve type parameter T", "main.a:7:52"},
		{"mutable parameters", `interface Animal { readonly name: string; }
interface Dog extends Animal { readonly bark: string; }
function serve(dogs: Dog[]): string;
function serve(animals: Animal[]): string { animals.push({ name: 'cat' }); return 'written'; }
function run(dogs: Dog[]): string { return serve(dogs); }
`, "overload 1 of serve parameter dogs", "main.a:5:44"},
		{"result covariance", `interface Animal { readonly name: string; }
interface Dog extends Animal { readonly bark: string; }
function adopt(name: string): Dog;
function adopt(name: string): Animal { return { name }; }
function run(name: string): Dog { return adopt(name); }
`, "overload 1 of adopt result", "main.a:5:42"},
	}
	for _, probe := range probes {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) ||
				!strings.Contains(refused.What, probe.diagnostic) ||
				!strings.HasSuffix(refused.Where, probe.where) {
				test.Fatalf(
					"expected strict overload refusal naming %q at %s; got %v",
					probe.diagnostic,
					probe.where,
					lowerSourceError,
				)
			}
		})
	}
}

// The ruling's own proof (#4czdn4q): result covariance's set, declared with no call, lowers. Its overload 1
// is unserved, and nothing resolves to it, so nothing stops. Mutant: censusOverloads returning the set's
// first error at the declaration again, and this stops at line 3.
func TestCensusOverloadUncalledLowers(test *testing.T) {
	test.Parallel()
	if _, lowerSourceError := lowerSource(test, `interface Animal { readonly name: string; }
interface Dog extends Animal { readonly bark: string; }
function adopt(name: string): Dog;
function adopt(name: string): Animal { return { name }; }
`); lowerSourceError != nil {
		test.Fatalf("an uncalled set with an unserved overload stopped: %v", lowerSourceError)
	}
}

func TestCensusSmallFiniteKeyRead(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNode(
		test,
		`const wildcardMatchers = { files: 'file', directories: 'directory', exclude: 'excluded' };
function pick(usage: 'files' | 'directories' | 'exclude'): string { return wildcardMatchers[usage]; }
console.log(pick('files'));
`,
	)
}

func TestCensusRestMutableElements(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `interface Animal { readonly name: string; }
interface Dog extends Animal { readonly bark: string; }
interface House { pet: Animal; }
interface DogHouse { pet: Dog; }
function replace(...houses: House[]): void { for (const house of houses) { house.pet = { name: 'cat' }; } }
const houses: DogHouse[] = [{ pet: { name: 'dog', bark: 'woof' } }];
const first = houses[0] ?? { pet: { name: 'fallback', bark: 'fallback' } };
replace(...houses);
console.log(first.pet.bark);
`)
	var refused *Refused
	if !errors.As(lowerSourceError, &refused) {
		test.Fatalf("a rest copy still shares mutable elements; expected refusal, got %v", lowerSourceError)
	}
	test.Logf("rest element relation: %v", refused)
}

// Flow-narrowed never is not an executable arm that fails to return.
func TestCensusBooleanDeadBranch(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/oracle/testdata/census_boolean_dead_branch.a
	source, readError := os.ReadFile("../../tests/oracle/testdata/census_boolean_dead_branch.a")
	if readError != nil {
		test.Fatal(readError)
	}
	lowersAndAgreesWithNode(test, string(source))
}
