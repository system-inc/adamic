package lower

import (
	"errors"
	"strings"
	"testing"
)

const classMergeWriteSource = `interface X { a: number; f?: string }
function put(x: X, value: string): void { x.f = value; }
function read(x: X): string { return String(x.f) + "/" + typeof x.f; }
class Merged { a = 1; }
interface Merged { f?: string; }
const m = new Merged();
put(m, "m");
console.log(read(m) + " " + Object.keys(m).join(","));
`

func TestClassMergeRefusal(test *testing.T) {
	test.Parallel()
	const inherited = "Adamic 0.1 refuses an interface declaration merged into class Merged, adding member "
	const optional = "Adamic 0.1 refuses an interface declaration merged into class Merged, adding member f; declare f on the class itself"
	for _, probe := range []struct {
		name, source, want string
	}{
		{"optional_write", classMergeWriteSource, "main.a:5:1: " + optional},
		{"optional_read", `class Merged { a = 1; }
interface Merged { f?: string; }
const m = new Merged();
console.log(String(m.f));
`, "main.a:2:1: " + optional},
		{"required_unused", `class Base { inherited = 2; }
class Merged extends Base { a = 1; }
interface Merged { a: number; inherited: number; g: string; later: number; }
`, "main.a:3:1: Adamic 0.1 refuses an interface declaration merged into class Merged, adding member g; " +
			"declare g on the class itself"},
		{"namespace_unused", `class Merged { a = 1; static duplicate = 0; }
namespace Merged { export type duplicate = number; const local = 0; export const k = 1, later = 2; }
`, "main.a:2:1: Adamic 0.1 refuses a namespace declaration merged into class Merged, adding member k; declare k as a " +
			"static member on the class itself or export it separately"},
		{
			"namespace_class_merge_twin",
			`class N {} namespace N {export const x=1;}`,
			"main.a:1:12: Adamic 0.1 refuses a namespace declaration merged into class N, adding member x; declare x as a static member on the class itself or export it separately",
		},
		{"m01", `interface Extra { f?: string; g: string }
class Merged { a = 1 }
interface Merged extends Extra {}
`, "main.a:3:1: " + inherited + "f; declare f on the class itself"},
		{"m02", `interface Extra { f?: string; g: string }
class Merged { a = 1 }
interface Merged extends Extra { a: number }
`, "main.a:3:1: " + inherited + "f; declare f on the class itself"},
		{"m09", `class Base { b = 1 }
class Merged { a = 1 }
interface Merged extends Base {}
console.log(String(new Merged().b + 1));
`, "main.a:3:1: " + inherited + "b; declare b on the class itself"},
		{"m10", `interface Extra<T> { g: T }
class Merged { a = 1 }
interface Merged extends Extra<string> {}
`, "main.a:3:1: " + inherited + "g; declare g on the class itself"},
		{"m12", `interface Extra { run(): number }
class Merged { a = 1 }
interface Merged extends Extra {}
`, "main.a:3:1: " + inherited + "run; declare run on the class itself"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, probe.source)
			var refused *Refused
			if !errors.As(lowerSourceError, &refused) {
				test.Fatalf("want Refused %q, got %v", probe.want, lowerSourceError)
			}
			got := refused.Error()
			if slash := strings.LastIndex(refused.Where, "/"); slash >= 0 {
				got = got[slash+1:]
			}
			if got != probe.want {
				test.Fatalf("got %q, want %q", got, probe.want)
			}
			test.Log(got)
		})
	}
}

func TestClassMergeAllowed(test *testing.T) {
	test.Parallel()
	test.Run("class_field", func(test *testing.T) {
		test.Parallel()
		source := strings.Replace(classMergeWriteSource,
			"class Merged { a = 1; }\ninterface Merged { f?: string; }",
			"class Merged { a = 1; f?: string; }", 1)
		lowersAndAgreesWithNodeAs(test, source, ".a")
	})
	test.Run("duplicate_field", func(test *testing.T) {
		test.Parallel()
		lowersAndAgreesWithNodeAs(test, `class Present { promised = 7; }
interface Present { promised: number; }
console.log(String(new Present().promised));
`, ".a")
	})
	test.Run("inherited_field", func(test *testing.T) {
		test.Parallel()
		lowersAndAgreesWithNodeAs(test, `class Base { promised = 8; }
class Present extends Base {}
interface Present { promised: number; }
console.log(String(new Present().promised));
`, ".a")
	})
	test.Run("m11", func(test *testing.T) {
		test.Parallel()
		lowersAndAgreesWithNodeAs(test, `interface Extra { f?: string; g: string }
class Merged { a = 1; f?: string = "f"; g = "g"; }
interface Merged extends Extra {}
const m = new Merged();
console.log(String(m.f) + m.g);
`, ".a")
	})
	test.Run("typescript", func(test *testing.T) {
		test.Parallel()
		// The TypeScript merge reserves f on Merged, so a write through X
		// reaches a slot even before the instance has an own property for f.
		lowersAndAgreesWithNodeAs(test, classMergeWriteSource, ".ts")
	})
	for _, probe := range []struct {
		name, source string
	}{
		{"interfaces", `interface Both { a: number; }
interface Both { f: string; }
const x: Both = { a: 1, f: "m" };
console.log(x.f);
`},
		{"empty_interface", `class Merged { a = 1; }
interface Merged {}
console.log(String(new Merged().a));
`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(test, probe.source); lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
		})
	}
}
