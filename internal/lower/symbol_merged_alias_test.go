package lower

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A type import sharing the constructor's name leaves the local function as the getter's value.
// Following the alias unconditionally in symbol makes the allocator cast fail to lower.
func TestSymbolMergedAliasConstructor(test *testing.T) {
	test.Parallel()
	checkSymbolAliasConstructor(test, "Node", "Node", "NodeObject as any")
}

// The same allocator works with separate type and function names.
// A guard that drops the ordinary local function symbol makes this control fail.
func TestSymbolMergedAliasDistinctNames(test *testing.T) {
	test.Parallel()
	checkSymbolAliasConstructor(test, "Nd", "NodeObject", "NodeObject as any")
}

// The allocator's intersection cast checks the symbol of the typeof operand against the constructor.
// Resolving the query through the type import makes the cast fail to lower.
func TestSymbolMergedAliasTypeQuery(test *testing.T) {
	test.Parallel()
	checkSymbolAliasConstructor(
		test,
		"Box",
		"Box",
		`NodeObject as typeof NodeObject & ReturnType<Allocator["getNodeConstructor"]>`,
	)
}

func checkSymbolAliasConstructor(test *testing.T, interfaceName, functionName, cast string) {
	test.Helper()
	const members = " { kind: number; pos: number; end: number }\n"
	const constructor = `function NodeObject(this: Nd, kind: number, pos: number, end: number): void {
    this.kind = kind;
    this.pos = pos;
    this.end = end;
}
`
	source := strings.Replace(
		functionConstructorProgram(constructor, "", ""),
		"interface Nd"+members,
		"import type { Nd } from './types';\n",
		1,
	)
	source = strings.Replace(source, "NodeObject as any", cast, 1)
	source = strings.NewReplacer("Nd", interfaceName, "NodeObject", functionName).Replace(source)
	path := writeAgreementSource(test, "main.ts", source)
	if writeError := os.WriteFile(
		filepath.Join(filepath.Dir(path), "types.ts"),
		[]byte("export interface "+interfaceName+members),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	program := agreeEntry(test, path, nil, 0, nil, nil)
	const want = "7 -1 -1\n9\n"
	if code, out, errs := brandedNative(test, program); code != 0 || out != want || errs != "" {
		test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node stdout %q", code, out, errs, want)
	}
}

// Calling an imported function still follows its alias to the exported value.
// Skipping alias resolution for value imports makes this call fail to lower.
func TestSymbolMergedAliasValueImport(test *testing.T) {
	test.Parallel()
	path := writeAgreementSource(test, "main.ts", "import { make } from './lib.ts';\nconsole.log(String(make(1)));\n")
	if writeError := os.WriteFile(
		filepath.Join(filepath.Dir(path), "lib.ts"),
		[]byte("export function make(value: number): number { return value + 1; }\n"),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	program := agreeEntry(test, path, nil, 0, nil, nil)
	const want = "2\n"
	if code, out, errs := brandedNative(test, program); code != 0 || out != want || errs != "" {
		test.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node stdout %q", code, out, errs, want)
	}
}

// A generic annotation leaves the accessor owner open, so enumeration retains its conservative refusal.
// Omitting type-position alias resolution admits the merged row while the distinct names still stop.
func TestSymbolMergedAliasGenericTypeStaysOpen(test *testing.T) {
	test.Parallel()
	var types strings.Builder
	for level := range enumerationReachLevels - 1 {
		types.WriteString("interface Link" + strconv.Itoa(level) + " { next: Link" + strconv.Itoa(level+1) + " }\n")
	}
	types.WriteString("interface Link" + strconv.Itoa(enumerationReachLevels-1) + " { value: number }\n")
	types.WriteString("export interface Box<T> { value: T; readonly size: number; tag: string; link: Link0 }\n")
	types.WriteString("export const chain: Link0 = " +
		strings.Repeat("{ next: ", enumerationReachLevels-1) +
		"{ value: 1 }" +
		strings.Repeat(" }", enumerationReachLevels-1) +
		";\n")
	types.WriteString("export function enumerate(): string { return Object.values({ x: 1, y: 2 }).join(','); }\n")
	for _, functionName := range []string{"Box", "BoxObject"} {
		test.Run(functionName, func(test *testing.T) {
			test.Parallel()
			main := `import type { Box } from "./types";
import { chain, enumerate } from "./types";
function ` + functionName + `(this: Box<number>): void {}
function measure<T extends string>(tag: T): number {
    const box: Box<number> = { value: 4, get size(): number { return 8; }, tag, link: chain };
    return box.size;
}
console.log(enumerate());
console.log(String(measure("box")));
`
			_, lowerModulesError := lowerModules(test, map[string]string{"types.ts": types.String(), "main.ts": main})
			var refused *Refused
			if !errors.As(lowerModulesError, &refused) || refused.What+"; "+refused.Fix != enumerationReachRefusal {
				test.Fatalf("want %q, got %v", enumerationReachRefusal, lowerModulesError)
			}
			test.Log(lowerModulesError)
		})
	}
}
