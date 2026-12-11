package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

func TestProcessEnvironmentRejectsNonReadUses(test *testing.T) {
	test.Parallel()
	for _, one := range []struct{ name, source, want string }{
		{"non-string value", `process.env.X = undefined;`, "written with a non-string value"},
		{"non-string write key", `process.env[0] = 'value';`, "read with a non-string key"},
		{"non-string delete key", `delete process.env[0];`, "read with a non-string key"},
		{"optional delete", `delete process.env?.X;`, "used as a value (optional chain)"},
		{"alias write", `const environment = process.env; environment.X = 'value';`, "used as a value"},
		{"alias delete", `const environment = process.env; delete environment.X;`, "used as a value"},
		{"nullish compound", `process.env.X ??= 'value';`, "written"},
		{"prototype write", `process.env['__proto__'] = 'value';`, "mutation with literal prototype key __proto__"},
		{
			"prototype delete",
			`delete process.env['__lookupGetter__'];`,
			"mutation with literal prototype key __lookupGetter__",
		},
		{"compound", `process.env.X += 'value';`, "written"},
		{
			"passed",
			`function accept(value: object): void {console.log('called');} accept(process.env);`,
			"used as a value",
		},
		{"stored", `const environment = process.env;`, "used as a value"},
		{"spread", `const environment = {...process.env};`, "used as a value"},
		{"keys", `console.log(Object.keys(process.env));`, "used as a value"},
		{"in", `console.log('X' in process.env);`, "used as a value"},
		{"in prototype", `const key = 'toString'; console.log(key in process.env);`, "used as a value"},
		{"forin", `for (const key in process.env) console.log(key);`, "used as a value"},
		{"optional", `console.log(process.env?.X);`, "used as a value"},
		{"number", `console.log(process.env[0]);`, "read with a non-string key"},
	} {
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, `import process from 'node:process'; `+one.source)
			var notYet *NotYet
			if !errors.As(lowerSourceError, &notYet) ||
				!strings.Contains(notYet.What, "node:process.Process.env "+one.want) {
				test.Fatalf("want env NotYet %s, got %v", one.want, lowerSourceError)
			}
		})
	}
}

// A literal key that lib's Object declares, such as toString, is that member to TypeScript 4c947079's checker and
// not the environment's string index, so a write or delete through it never reaches the lowering: Load refuses it.
// The prototype guard above is pinned with keys lib doesn't declare, which still read through the index.
func TestProcessEnvironmentDeclaredPrototypeKeysAreRefusedByTheChecker(test *testing.T) {
	test.Parallel()
	for _, one := range []struct{ name, source, code string }{
		{"write", `process.env['toString'] = 'value';`, "TS2322"},
		{"delete", `delete process.env['toString'];`, "TS2790"},
	} {
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			source := writeAgreementSource(test, "main.a", `import process from 'node:process'; `+one.source)
			_, loadError := load.Load([]string{source})
			if loadError == nil || !strings.Contains(loadError.Error(), one.code) {
				test.Fatalf("want Load to refuse with %s, got %v", one.code, loadError)
			}
		})
	}
}

func TestProcessEnvironmentRefusesLiteralPrototypeNames(test *testing.T) {
	test.Parallel()
	for _, key := range ir.NodeEnvironmentPrototypeKeys {
		test.Run(key, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(
				test,
				`import process from 'node:process'; console.log(process.env.`+key+`);`,
			)
			var notYet *NotYet
			if !errors.As(lowerSourceError, &notYet) ||
				!strings.Contains(notYet.What, "literal prototype key "+key) ||
				!strings.Contains(notYet.What, "process.env['NAME']") ||
				!strings.Contains(notYet.What, "plain object") {
				test.Fatalf("want located prototype NotYet with fix, got %v", lowerSourceError)
			}
		})
	}
}

// The paired oracle TestProcessEnvironmentAdmittedUsesMatchNode runs these uses
// natively, under ASan and counting, and through the JavaScript backend.
func TestProcessEnvironmentAdmitsStringWritesAndDeletes(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		`process.env.X = 'value';`,
		`const value = (process.env.X = 'a'); console.log(value);`,
		`const ok = delete process.env.X; console.log(String(ok));`,
		`function write(key: 'A' | 'B', value: 'x' | 'y'): void { process.env[key] = value; } write('A', 'x');`,
		`const key = 'X'; process.env[key] = 'value';`,
		`delete process.env.X;`,
		`const key = 'X'; delete process.env[key];`,
	} {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceError := lowerSource(
				test,
				`import process from 'node:process'; `+source,
			); lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
		})
	}
}
