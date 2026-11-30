package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A type import sharing the constructor's name leaves the local function as the getter's value.
// Following the alias unconditionally in symbol makes the allocator cast fail to lower.
func TestSymbolMergedAliasConstructor(t *testing.T) {
	t.Parallel()
	checkSymbolAliasConstructor(t, "Node", "Node")
}

// The same allocator works with separate type and function names.
// A guard that drops the ordinary local function symbol makes this control fail.
func TestSymbolMergedAliasDistinctNames(t *testing.T) {
	t.Parallel()
	checkSymbolAliasConstructor(t, "Nd", "NodeObject")
}

func checkSymbolAliasConstructor(t *testing.T, interfaceName, functionName string) {
	t.Helper()
	const members = " { kind: number; pos: number; end: number }\n"
	const constructor = `function NodeObject(this: Nd, kind: number, pos: number, end: number): void {
    this.kind = kind;
    this.pos = pos;
    this.end = end;
}
`
	source := strings.Replace(functionConstructorProgram(constructor, "", ""), "interface Nd"+members, "import type { Nd } from './types';\n", 1)
	source = strings.NewReplacer("Nd", interfaceName, "NodeObject", functionName).Replace(source)
	path := writeAgreementSource(t, "main.ts", source)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "types.ts"), []byte("export interface "+interfaceName+members), 0o644); err != nil {
		t.Fatal(err)
	}
	program := agreeEntry(t, path, nil, 0, nil, nil)
	const want = "7 -1 -1\n9\n"
	if code, out, errs := brandedNative(t, program); code != 0 || out != want || errs != "" {
		t.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node stdout %q", code, out, errs, want)
	}
}

// Calling an imported function still follows its alias to the exported value.
// Skipping alias resolution for value imports makes this call fail to lower.
func TestSymbolMergedAliasValueImport(t *testing.T) {
	t.Parallel()
	path := writeAgreementSource(t, "main.ts", "import { make } from './lib.ts';\nconsole.log(String(make(1)));\n")
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "lib.ts"), []byte("export function make(value: number): number { return value + 1; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	program := agreeEntry(t, path, nil, 0, nil, nil)
	const want = "2\n"
	if code, out, errs := brandedNative(t, program); code != 0 || out != want || errs != "" {
		t.Fatalf("native: exit %d stdout %q stderr %q, want exit 0 and Node stdout %q", code, out, errs, want)
	}
}
