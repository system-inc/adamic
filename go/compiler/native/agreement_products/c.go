package agreement_products

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// programs are every program go/compiler/lower's native agreement rows build, by the name of the row that runs it. A
// row reaches its program by name, and the lower agreement C (C) holds each one's source and the C the compiler lowers
// it to, planted as Plant plants it, so a runner that reads products and never builds them (ADAMIC_BUILD_CACHE=read)
// finds every one. A program not here has no product: lower's TestNativeAgreementRowsNameRegisteredPrograms holds every
// row to a name here and every name here to a row.
var programs = map[string]string{
	"ArrayNarrowingOptionalNumber":  "const items: (number | undefined)[] = [1, 2];\nif (items.every(value => value !== undefined)) console.log('total ' + items.reduce((a, b) => a + b, 0));\n",
	"ArrayNarrowingOptionalString":  "const items: (string | undefined)[] = ['a', 'b'];\nif (items.every(value => value !== undefined)) console.log(items.join(''));\n",
	"ArrayNarrowingSomeNegated":     "function isNumber(value: string | number): value is number { return typeof value === 'number'; }\nconst items: (string | number)[] = ['a', 'b', 1];\nitems.pop();\nif (!items.some(isNumber)) {\n let text = '';\n for (const value of items) if (typeof value === 'string') text += value;\n console.log(text);\n}\n",
	"ArrayNarrowingFindLastIndex":   "function isNumber(value: string | number): value is number { return typeof value === 'number'; }\nconst items: (string | number)[] = ['x', 2, 4];\nconsole.log('index ' + items.findLastIndex(isNumber));\n",
	"ArrayNarrowingPreservedUnion":  "function isScalar(value: string | number | boolean): value is string | number { return typeof value !== 'boolean'; }\nconst items: (string | number | boolean)[] = [1, 'b'];\nif (items.every(isScalar)) {\n for (const value of items) console.log(typeof value === 'number' ? 'number ' + value : value);\n}\n",
	"ArrayNarrowingBooleanCallback": "const items: (string | number)[] = [1, 2, 'discard'];\nitems.pop();\nconsole.log(String(items.every((value): boolean => typeof value === 'number')));\n",
	"FX5MixedLiteral":               "const items: (string | number)[] = [1, 'a'];\nconsole.log(`${typeof items[0]} ${items[0]}`);\nconsole.log(`${typeof items[1]} ${items[1]}`);\n",
	"RegExpUnicodeClassSource":      "const regex = new RegExp('[[/]/', 'u'); console.log(`${regex.source}|${regex.flags}|${regex.test('//')}`);",
	"RegExpSlashClassSource":        "const regex = new RegExp('[/]/', 'u'); console.log(`${regex.source}|${regex.flags}|${regex.test('//')}`);",
	"RegExpEscapedSlashSource":      "const regex = new RegExp('\\\\/', 'u'); console.log(`${regex.source}|${regex.flags}|${regex.test('/')}`);",
	"TypedArrayFromArray": `const values = new Uint8Array([1, 2]);
console.log(values.length.toString());
for (const value of values) { console.log(value.toString()); }
`,
	"TypedArrayFromEmptyArray": `const values = new Uint8Array([]);
console.log(values.length.toString());
for (const value of values) { console.log(value.toString()); }
`,
	"ObjectDestructuringAssignmentWiden": `function parse(text: string): { major: number; minor: number; ` +
		`prerelease: string } {
	return { major: text.length, minor: 2, prerelease: 'beta.1' };
}
class Version {
	readonly major: number;
	readonly minor: number;
	readonly prerelease: readonly string[];
	constructor(major: number | string, minor = 0, prerelease: string | readonly string[] = '') {
		if (typeof major === 'string') {
			const result = parse(major);
			({ major, minor, prerelease } = result);
		}
		this.major = major;
		this.minor = minor;
		this.prerelease = typeof prerelease === 'string' ? prerelease.split('.') : prerelease;
	}
}
const parsed = new Version('1.2.3');
const given = new Version(4, 5, ['rc']);
console.log(` + "`${parsed.major}.${parsed.minor}-${parsed.prerelease.join('.')} " +
		"${given.major}.${given.minor}-${given.prerelease.join('.')}`" + `);
`,
	"ObjectDestructuringAssignmentGetter": `class Clock {
	count = 0;
	readonly minor: number = 7;
	get major(): number {
		this.count += 1;
		return this.count * 10;
	}
}
let major: number | string = 'none';
let minor = 0;
const clock = new Clock();
({ major, minor } = clock);
({ major } = clock);
console.log(` + "`${major} ${minor} ${clock.count}`" + `);
`,
	"ObjectDestructuringAssignmentSwap": `let first: number | string = 1;
let second: number | string = 'two';
const pair = { first: second, second: first };
({ first, second } = pair);
console.log(` + "`${first} ${second}`" + `);
`,
	"PlantedWrongOutput": "console.log('computed');",
	"PlantedWrongExit":   "console.log('computed');",
}

// Programs are the names of every program the lower agreement C holds, sorted.
func Programs() []string {
	return slices.Sorted(maps.Keys(programs))
}

// Plant is the program name's C as its row builds it: code, with the wrong native answer the row plants, for a row that
// plants one, which fails rather than plants when the C has no site for it; code as it is for every other row. Only
// native shows a planted answer: the row's JavaScript is lowered from the same source, unplanted.
func Plant(name, code string) (string, error) {
	switch name {
	case "PlantedWrongOutput":
		return strings.ReplaceAll(code, "computed", "wrong"), nil
	case "PlantedWrongExit":
		// main returns the host's exit status (process.exitCode, else 0); plant a fixed 7 there.
		const exit = "return adamic_host_exit_status();"
		index := strings.LastIndex(code, exit)
		if index < 0 {
			return "", errors.New("native main has no successful exit to mutate")
		}
		return code[:index] + strings.Replace(code[index:], exit, "return 7;", 1), nil
	}
	return code, nil
}

// C is the lower agreement C, built: the directory holding, for every program, <name>/main.a, its source, and
// <name>/main.c, the C stage 0's `adamic c` lowers it to, planted (Plant). Its owner is go/compiler/lower's
// TestProduct_LowerAgreementC; every other test finds it (FindC).
//
// An agreement native's C was a file its test wrote before the native's window, a read the window can only refuse as
// temp not made by this run (#egjbcre, Builder's traced run). A handed input a test writes is a product, valued by its
// key (Node's ruling, the rule of #zb9268t's shards): so the C is this product, and each native is handed its
// <name>/main.c, a product read its window values by this product's key.
//
// It's a LeanProductOf build of what it's handed, the stage 0 compiler (build_cache.AdamicBuiltElsewhere, found first),
// whose window values that binary by its product's key: every file of the tree it compiles (lower, load and
// prelude.d.ts, ir, native's C emitter and the rest, go/command/adamic's GoInputs). The programs and their plants are
// this package's code, keyed by its recipe and its Files. Outside a trace it's keyed by Inputs alone, which hold the
// compiler's product and declare this package, so a change to the lowering misses it on every machine.
func C(test testing.TB) string {
	test.Helper()
	inputs := cInputs(test)
	adamic := build_cache.AdamicBuiltElsewhere(test)
	return build_cache.LeanProductOf(test, build_cache.Handed{Inputs: inputs, Paths: []string{adamic}}, BuildAgreementC)
}

// FindC is the lower agreement C for a test that reads it and whose product test waits for owner, C's product test, in
// go/command/steward/policy/product-order.json: under the trace it's found by name, failing and naming owner when it
// isn't there, and never built, as runtime_products.Archive finds an archive; outside the trace it's built as C builds
// it, the stage 0 compiler found only when it's missed, so a runner that finds the C never fetches the compiler.
func FindC(test testing.TB, owner string) string {
	test.Helper()
	inputs := cInputs(test)
	return build_cache.BuiltElsewhere(test, "the lower agreement C", inputs, owner, func(directory string) error {
		return BuildAgreementC(build_cache.Handed{Inputs: inputs, Paths: []string{build_cache.Adamic(test)}}, directory)
	})
}

// cInputs is CInputs in this repository.
func cInputs(test testing.TB) build_cache.Inputs {
	test.Helper()
	inputs, inputsError := CInputs(build_cache.Absolute("<repository>"))
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return inputs
}

// CInputs key the lower agreement C: its name, the platform, this package, which holds the programs and their plants,
// and the stage 0 compiler by its product's key in the tree at root, which holds every file it compiles, its flags, its
// go and the modules it links.
func CInputs(root string) (build_cache.Inputs, error) {
	adamic, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		return build_cache.Inputs{}, goBuildInInputsError
	}
	return build_cache.HoldingProducts(root, build_cache.Inputs{
		// v1: lowered by stage 0's `adamic c` in a build of what it's handed (#egjbcre).
		Name:      "lower agreement C v1",
		Files:     []string{"go/compiler/native/agreement_products"},
		Toolchain: platform(),
	}, adamic)
}

// BuildAgreementC writes every program's source into directory, <name>/main.a, and runs the compiler it's handed, stage
// 0 by its absolute path, as `adamic c main.a` in <name>, keeping the C it prints, planted (Plant), as <name>/main.c.
// It's a top-level function of what it's handed alone (build_cache.LeanProductOf): no test, no package state but the
// programs' table, no environment (runtime_products' TestTheAgreementCBuildReachesOnlyItsDeclaredFiles). The source
// sits in the product's own directory, which reads the same every run, never in `TMPDIR`; the C is the same bytes
// wherever the source is, and the same as go/compiler/lower's tests lower it in process
// (TestNativeAgreementLeanBuildIsBuildsBytes).
func BuildAgreementC(handed build_cache.Handed, directory string) error {
	if len(handed.Paths) != 1 {
		return fmt.Errorf("agreement_products: handed %q, want the stage 0 compiler", handed.Paths)
	}
	for name, source := range programs {
		program := filepath.Join(directory, name)
		if createDirectoryError := os.Mkdir(program, 0o755); createDirectoryError != nil {
			return createDirectoryError
		}
		if writeError := os.WriteFile(filepath.Join(program, "main.a"), []byte(source), 0o644); writeError != nil {
			return writeError
		}
		command := toolchain.CommandIn(program, handed.Paths[0], "c", "main.a")
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		if runError := command.Run(); runError != nil {
			return fmt.Errorf("agreement_products: adamic c %s: %w\n%s", name, runError, stderr.Bytes())
		}
		code, plantError := Plant(name, stdout.String())
		if plantError != nil {
			return fmt.Errorf("agreement_products: %s: %w", name, plantError)
		}
		if writeError := os.WriteFile(filepath.Join(program, "main.c"), []byte(code), 0o644); writeError != nil {
			return writeError
		}
	}
	return nil
}
