package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Ruling: Adamic.md#adaptations.meter-meaning-preserving.
func TestAdaptOptionalPropertiesPreservesRuntimeAndDisk(test *testing.T) {
	test.Parallel()
	const name = "testdata/optional/main.ts"
	source, readError := os.ReadFile(name)
	if readError != nil {
		test.Fatal(readError)
	}
	_, before := load.Load([]string{name})
	if optionalDiagnosticCount(before) != 5 {
		test.Fatalf("want five exact-optional diagnostics, got %v", before)
	}
	overlay, rewrites, adaptationsError := adaptations([]string{name}, before)
	if adaptationsError != nil {
		test.Fatal(adaptationsError)
	}
	absolute, absolutePathError := filepath.Abs(name)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	adapted := overlay[absolute]
	if len(rewrites) != 1 ||
		rewrites[0].Rewrite != optionalRewrite ||
		rewrites[0].Removed != 5 ||
		rewrites[0].DeclarationsChanged != 3 {
		test.Fatalf("adaptations = %#v", rewrites)
	}
	if _, loadOverlayError := load.LoadOverlay([]string{name}, overlay); loadOverlayError != nil {
		test.Fatal(loadOverlayError)
	}
	if !strings.Contains(adapted, "callback?: (() => string) | undefined") {
		test.Fatalf("function union precedence not preserved: %s", adapted)
	}
	want := []byte("p\ntrue true p,callback\ntrue true\ntrue true\n")
	for label, text := range map[string]string{"original": string(source), "adapted": adapted} {
		actual := nodeOptionalSource(test, text)
		if !bytes.Equal(actual, want) {
			test.Fatalf("%s runtime output = %q, want %q", label, actual, want)
		}
	}
	after, readError := os.ReadFile(name)
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(source, after) {
		test.Fatal("adaptation changed source on disk")
	}
	_, afterCheck := load.LoadOverlay([]string{name}, overlay)
	next, changed, optionalAdaptationsError := optionalAdaptations([]string{name}, overlay, afterCheck)
	if optionalAdaptationsError != nil || changed != 0 || next[absolute] != adapted {
		test.Fatalf("not idempotent: changed=%d, err=%v", changed, optionalAdaptationsError)
	}
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/command/adamic_meter/testdata/optional/*
	measured, measureError := measure("testdata/optional", true)
	if measureError != nil {
		test.Fatal(measureError)
	}
	if measured.FilesReachingLowering != 1 {
		test.Fatalf("lowering entries = %d, reasons %#v", measured.FilesReachingLowering, measured.Reasons)
	}
}

func nodeOptionalSource(test *testing.T, source string) []byte {
	test.Helper()
	command := toolchain.Command(
		"node",
		"--disable-warning=ExperimentalWarning",
		"--input-type=module",
		"-e",
		`import {stripTypeScriptTypes} from 'node:module'; let source = ''; for await (const part of process.stdin) source += part; await import('data:text/javascript;base64,' + Buffer.from(stripTypeScriptTypes(source)).toString('base64'));`,
	)
	command.Stdin = strings.NewReader(source)
	out, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("Node source oracle: %v\n%s", combinedOutputError, out)
	}
	return out
}

func TestOptionalAdaptationLeavesUnsafeContractsRejected(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name, source string
		code         string
	}{
		{"required", "interface S { p: string }; const s: S = {p: 'x'}; s.p = undefined;", "2322"},
		{"wrong value", "interface S { p?: string }; const s: S = {}; s.p = 42;", "2322"},
		{"indexed read", "interface S { p?: string }; const s: S = {}; const a: string[] = []; s.p = a[0];", "2412"},
		{"live method", "class S { f?(): string { return 'x'; } }; const s = new S(); s.f = undefined;", "2412"},
		{
			"generic",
			"interface S { p?: string }; function f<T extends S>(s: T, p: string | undefined): void { s.p = p; }",
			"2412",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.ts")
			if writeError := os.WriteFile(path, []byte(testCase.source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			_, before := load.Load([]string{path})
			if diagnosticCount(before, testCase.code) == 0 {
				test.Fatalf("missing initial diagnostic %s: %v", testCase.code, before)
			}
			overlay, rewrites, adaptationsError := adaptations([]string{path}, before)
			if adaptationsError != nil {
				test.Fatal(adaptationsError)
			}
			if len(rewrites) != 0 || len(overlay) != 0 {
				test.Fatalf("unsafe contract adapted: %#v %#v", rewrites, overlay)
			}
			_, after := load.LoadOverlay([]string{path}, overlay)
			if diagnosticCount(after, testCase.code) == 0 {
				test.Fatalf("lost diagnostic %s: %v", testCase.code, after)
			}
		})
	}
}

func TestOptionalAdaptationRechecksPresenceNarrowing(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.ts")
	source := "interface S { p?: string }; const s: S = {}; s.p = undefined; function f(s: S): number { if ('p' in s) return s.p.length; return 0; }"
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	_, before := load.Load([]string{path})
	overlay, rewrites, adaptationsError := adaptations([]string{path}, before)
	if adaptationsError != nil {
		test.Fatal(adaptationsError)
	}
	if len(rewrites) != 1 || rewrites[0].Removed != 1 {
		test.Fatalf("adaptations = %#v", rewrites)
	}
	_, after := load.LoadOverlay([]string{path}, overlay)
	if diagnosticCount(after, "18048") != 1 {
		test.Fatalf("presence consumer was not rechecked: %v", after)
	}
}

func TestOptionalAdaptationContextualDeclarations(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"interface S { p?: string }; function f(p: string | undefined): S { return {p}; }",
		"interface S { p?: string }; const s: S = {p: undefined}; void s;",
		"interface S {outer?: {inner?: string}}; const s: S={}; s.outer=undefined; const x: NonNullable<S['outer']>={};x.inner=undefined;",
		"interface S { p?: string }; function f(a: string[]): S { return {p: a.length ? a[0] : undefined}; }",
		"interface S { f?(p: number): string }; const s: S = {}; s.f = undefined;",
		"interface S { f?<T>(p: T): T }; const s: S = {}; s.f = undefined;",
		"interface S { p?: string }; function f(s: S): void { void s; }; f({p: undefined});",
		"interface A {p: string | undefined}; interface B {p?: string}; function f(a: A): B {return a;}",
		"interface A {kind: 'a';p?: string}; interface B {kind:'b';p?: string}; function f(p: string | undefined): A | B {return {kind:'a',p};}",
	} {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.ts")
			if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			_, before := load.Load([]string{path})
			if optionalDiagnosticCount(before) == 0 {
				test.Fatalf("initial diagnostic: %v", before)
			}
			overlay, rewrites, adaptationsError := adaptations([]string{path}, before)
			if adaptationsError != nil {
				test.Fatal(adaptationsError)
			}
			if len(rewrites) != 1 || rewrites[0].Removed != optionalDiagnosticCount(before) {
				test.Fatalf("adaptations = %#v", rewrites)
			}
			if _, loadOverlayError := load.LoadOverlay([]string{path}, overlay); loadOverlayError != nil {
				test.Fatal(loadOverlayError)
			}
		})
	}
}

func TestOptionalAdaptationOwnsOnlyNamedRoots(test *testing.T) {
	test.Parallel()
	dir := test.TempDir()
	external := filepath.Join(dir, "external.ts")
	main := filepath.Join(dir, "main.ts")
	if writeError := os.WriteFile(external, []byte("export interface S {p?: string}"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(
		main,
		[]byte("import type {S} from './external.ts'; const s:S={};s.p=undefined;"),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	_, before := load.Load([]string{main})
	overlay, rewrites, adaptationsError := adaptations([]string{main}, before)
	if adaptationsError != nil {
		test.Fatal(adaptationsError)
	}
	if len(overlay) != 0 || len(rewrites) != 0 {
		test.Fatalf("rewrote an external declaration: %#v %#v", overlay, rewrites)
	}
	_, after := load.LoadOverlay([]string{main}, overlay)
	if diagnosticCount(after, "2412") != 1 {
		test.Fatalf("external contract not preserved: %v", after)
	}
}

func TestOptionalAdaptationPreservesLiveMethodPlacement(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.ts")
	source := "class Action { optional?(): string { return 'x'; } }; const action = new Action(); console.log(`${Object.hasOwn(action, 'optional')} ${Object.hasOwn(Action.prototype, 'optional')}`); action.optional = undefined; interface Settings { value?: string }; const settings: Settings = {}; settings.value = undefined;"
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	_, before := load.Load([]string{path})
	if diagnosticCount(before, "2412") != 2 {
		test.Fatalf("initial diagnostic: %v", before)
	}
	overlay, rewrites, adaptationsError := adaptations([]string{path}, before)
	if adaptationsError != nil {
		test.Fatal(adaptationsError)
	}
	adapted, changed := overlay[path]
	if !changed {
		adapted = source
	}
	// Check Node first: a method-to-field mutant can typecheck and preserve calls while
	// changing own-property and prototype placement. The runtime oracle must catch it.
	actual := nodeOptionalSource(test, adapted)
	if !bytes.Equal(actual, []byte("false true\n")) {
		test.Fatalf("adapted live method runtime output = %q, want false true", actual)
	}
	want := strings.Replace(source, "value?: string", "value?: (string) | undefined", 1)
	if adapted != want ||
		len(rewrites) != 1 ||
		rewrites[0].Rewrite != optionalRewrite ||
		rewrites[0].Removed != 1 ||
		rewrites[0].DeclarationsChanged != 1 {
		test.Fatalf("only the optional property may change, not the live method: %#v %q", rewrites, adapted)
	}
	_, after := load.LoadOverlay([]string{path}, overlay)
	if diagnosticCount(after, "2412") != 1 {
		test.Fatalf("the live-method assignment must remain rejected: %v", after)
	}
}

func TestOptionalAdaptationUtf16AndAdamicExtension(test *testing.T) {
	test.Parallel()
	for _, extension := range []string{".ts", ".a", ".a.ts"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main"+extension)
			source := "const glyph = '😀'; interface S {p?: string}; const s: S = {}; s.p = undefined; void glyph;"
			if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			_, before := load.Load([]string{path})
			overlay, rewrites, adaptationsError := adaptations([]string{path}, before)
			if adaptationsError != nil {
				test.Fatal(adaptationsError)
			}
			if len(rewrites) != 1 || rewrites[0].Removed != 1 {
				test.Fatalf("adaptations = %#v; original=%v", rewrites, before)
			}
			if _, loadOverlayError := load.LoadOverlay([]string{path}, overlay); loadOverlayError != nil {
				test.Fatal(loadOverlayError)
			}
		})
	}
}
